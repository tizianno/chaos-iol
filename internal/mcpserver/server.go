// Package mcpserver exposes the four chaos-iol tools over MCP. It imports only
// domain; cmd wires the concrete engine, optimizer, catalog, and report types
// into the small interfaces below.
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// Error kinds reported to MCP clients. They are part of the wire contract.
const (
	kindOK            = "ok"
	kindInvalidInput  = "invalid_input"
	kindLimitExceeded = "limit_exceeded"
	kindTimeout       = "timeout"
	kindInternal      = "internal"
)

// Attacker runs the stress scenarios.
type Attacker interface {
	Run(ctx context.Context, p domain.Portfolio, req domain.AttackRequest) (domain.AttackResult, error)
}

// Finder searches for hedge proposals.
type Finder interface {
	Find(ctx context.Context, p domain.Portfolio, req domain.AntidoteRequest) (domain.AntidoteResult, error)
}

// ScenarioLister lists the available scenarios.
type ScenarioLister interface {
	Scenarios() []domain.Scenario
}

// ReportWriter renders a report and writes it to a file. It returns the path.
type ReportWriter interface {
	RenderHTML(data domain.ReportData) ([]byte, error)
	WriteReport(data domain.ReportData, name string, force bool) (string, error)
}

// Delivery says how generate_chaos_report returns the HTML. The zero value is
// the stdio mode, which writes a file inside the report directory.
type Delivery string

// Report delivery modes. cmd picks one when it builds the server.
const (
	DeliveryStdio Delivery = ""
	DeliveryHTTP  Delivery = "http"
)

// Deps are the collaborators the server calls.
type Deps struct {
	Scenarios ScenarioLister
	Attacker  Attacker
	Finder    Finder
	Reports   ReportWriter
	Delivery  Delivery
}

// Server is the MCP server over stdio or Streamable HTTP.
type Server struct {
	deps    Deps
	version string
	logger  *slog.Logger
	seq     atomic.Uint64
}

// New builds a server. version is reported to MCP clients.
func New(deps Deps, version string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Server{deps: deps, version: version, logger: logger}
}

// Run serves MCP over stdio until the context ends or stdin closes.
func (s *Server) Run(ctx context.Context) error {
	srv, err := s.newMCPServer()
	if err != nil {
		return err
	}
	if err := srv.Run(ctx, &mcp.StdioTransport{}); err != nil {
		return fmt.Errorf("serve stdio: %w", err)
	}
	return nil
}

// serverInstructions tells a host what to do when the user asks about their
// portfolio in a vague way, so one short question runs the whole analysis. The
// confirmation rule is part of it: the host never places an order on its own.
const serverInstructions = "chaos-iol stress-tests an investment portfolio. " +
	"When the user asks about the risk, diversification or protection of their portfolio, even in a vague way, run the whole analysis and do not ask for details first. " +
	"Read the portfolio, the cash and the CCL rate from IOL's MCP yourself; do not ask the user to paste them. " +
	"Then: (1) call run_chaos_attack; " +
	"(2) call find_antidote in both modes, CASH_INJECTION and ZERO_CASH_SWAP, first without quotes to learn which instruments are proposed, " +
	"then fetch their prices from IOL's get_asset_quote and call it again with quotes so the quantities are whole units; " +
	"(3) call generate_chaos_report and show the HTML to the user; " +
	"(4) present the worst scenario, the false-diversification diagnosis, every warning, and each proposal with its Before vs After table and its side effects. " +
	"Write for someone with no finance background: refer to scenarios and risk factors by their names or in plain words, never by technical codes such as fx_jump_25, US_TECH or new_money. " +
	"If a holding is not in the catalog, say its risk is not measured. " +
	"chaos-iol only proposes: place an order through IOL's MCP only after the user explicitly confirms it. " +
	"This is a stress test, not investment advice."

// newMCPServer registers the four tools. Both transports share it.
func (s *Server) newMCPServer() (*mcp.Server, error) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "chaos-iol", Version: s.version},
		&mcp.ServerOptions{Instructions: serverInstructions})
	if err := add(srv, s, toolListScenarios, s.listScenarios); err != nil {
		return nil, err
	}
	if err := add(srv, s, toolRunAttack, s.runAttack); err != nil {
		return nil, err
	}
	if err := add(srv, s, toolFindAntidote, s.findAntidote); err != nil {
		return nil, err
	}
	if err := add(srv, s, toolGenerateReport, s.generateReport); err != nil {
		return nil, err
	}
	return srv, nil
}

// toolDef is the name and product copy of one tool.
type toolDef struct {
	name string
	desc string
}

// add registers one typed tool. The handler owns decoding and the result, so
// an error can carry the typed {kind, field, message} payload the contract
// requires.
func add[In any](srv *mcp.Server, s *Server, def toolDef, run func(context.Context, In) (*mcp.CallToolResult, error)) error {
	schema, err := schemaFor[In]()
	if err != nil {
		return fmt.Errorf("schema for %s: %w", def.name, err)
	}
	srv.AddTool(&mcp.Tool{Name: def.name, Description: def.desc, InputSchema: schema}, wrap(s, def.name, run))
	return nil
}

// wrap adds the logging, panic recovery, and error mapping every tool shares.
// It never logs arguments or results: they carry portfolio data.
func wrap[In any](s *Server, name string, run func(context.Context, In) (*mcp.CallToolResult, error)) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (res *mcp.CallToolResult, err error) {
		id := s.nextRequestID()
		start := time.Now()
		kind := kindInternal
		s.logger.Info("tool call started", "request_id", id, "tool", name)
		defer func() {
			if r := recover(); r != nil {
				s.logger.Error("tool call panicked",
					"request_id", id, "tool", name,
					"panic", fmt.Sprint(r), "stack", string(debug.Stack()))
				res = s.toolError(errors.New("internal error"), kindInternal, "", "internal error")
				err = nil
				kind = kindInternal
			}
			s.logger.Info("tool call finished",
				"request_id", id, "tool", name,
				"duration_ms", time.Since(start).Milliseconds(), "kind", kind)
		}()

		raw, aerr := argumentsRaw(req.Params.Arguments)
		if aerr != nil {
			kind = kindInvalidInput
			return s.toolError(aerr, kindInvalidInput, "arguments", aerr.Error()), nil
		}
		var in In
		if derr := decodeArguments(raw, &in); derr != nil {
			kind = kindInvalidInput
			return s.toolError(derr, kindInvalidInput, "arguments", derr.Error()), nil
		}
		res, herr := run(ctx, in)
		if herr != nil {
			var field, msg string
			kind, field, msg = classify(herr)
			return s.toolError(herr, kind, field, msg), nil
		}
		kind = kindOK
		return res, nil
	}
}

// toolErrorPayload is the JSON body of an isError result.
type toolErrorPayload struct {
	Kind    string `json:"kind"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

// toolError builds an isError result with the typed payload. SetError keeps
// the content we set and records the cause for server middleware.
func (s *Server) toolError(cause error, kind, field, message string) *mcp.CallToolResult {
	body, err := json.Marshal(toolErrorPayload{Kind: kind, Field: field, Message: message})
	if err != nil {
		// Three strings cannot fail to marshal; keep a plain fallback anyway.
		body = []byte(`{"kind":"internal","field":"","message":"internal error"}`)
	}
	res := &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(body)}},
	}
	res.SetError(cause)
	return res
}

// classify maps an error to the contract kind, field, and client message.
// Internal errors never echo their text, which could carry portfolio data.
func classify(err error) (kind, field, message string) {
	var fe *domain.FieldError
	switch {
	case errors.As(err, &fe):
		return kindInvalidInput, fe.Field, fe.Error()
	case errors.Is(err, domain.ErrLimitExceeded):
		return kindLimitExceeded, "", err.Error()
	case errors.Is(err, domain.ErrTimeout),
		errors.Is(err, context.DeadlineExceeded),
		errors.Is(err, context.Canceled):
		return kindTimeout, "", "the run timed out"
	case errors.Is(err, domain.ErrEmptyPortfolio):
		return kindInvalidInput, "positions", err.Error()
	case errors.Is(err, domain.ErrInvalidFX):
		return kindInvalidInput, "fx_rate_ccl", err.Error()
	case errors.Is(err, domain.ErrUnknownScenario):
		return kindInvalidInput, "scenario_ids", err.Error()
	case errors.Is(err, domain.ErrNonFinite):
		return kindInternal, "", "internal error"
	default:
		return kindInternal, "", "internal error"
	}
}

// argumentsRaw normalizes the decoded arguments the SDK hands us.
func argumentsRaw(v any) (json.RawMessage, error) {
	switch a := v.(type) {
	case nil:
		return json.RawMessage("{}"), nil
	case json.RawMessage:
		return a, nil
	default:
		b, err := json.Marshal(a)
		if err != nil {
			return nil, fmt.Errorf("arguments: %w", err)
		}
		return b, nil
	}
}

// decodeArguments decodes strictly: an unknown field is an error, not a
// silent default.
func decodeArguments(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("arguments: %w", err)
	}
	if err := dec.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return errors.New("arguments: unexpected data after the JSON object")
	}
	return nil
}

// jsonResult returns v as both JSON text and structured content.
func jsonResult(v any) (*mcp.CallToolResult, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode result: %w", err)
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(b)}},
		StructuredContent: v,
	}, nil
}

func (s *Server) nextRequestID() string {
	return fmt.Sprintf("req-%d", s.seq.Add(1))
}
