package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// fakeScenarios lists one scenario.
type fakeScenarios struct{ scenarios []domain.Scenario }

func (f fakeScenarios) Scenarios() []domain.Scenario { return f.scenarios }

// fakeAttacker records whether it ran and returns a canned result or error.
type fakeAttacker struct {
	result domain.AttackResult
	err    error
	panics bool
	calls  int
}

func (f *fakeAttacker) Run(context.Context, domain.Portfolio, domain.AttackRequest) (domain.AttackResult, error) {
	f.calls++
	if f.panics {
		panic("boom")
	}
	return f.result, f.err
}

// fakeFinder returns a canned verdict.
type fakeFinder struct {
	result domain.AntidoteResult
	err    error
}

func (f fakeFinder) Find(context.Context, domain.Portfolio, domain.AntidoteRequest) (domain.AntidoteResult, error) {
	return f.result, f.err
}

// fakeReports records the file write and returns fixed HTML.
type fakeReports struct {
	path   string
	html   []byte
	writes int
}

func (f *fakeReports) RenderHTML(domain.ReportData) ([]byte, error) { return f.html, nil }

func (f *fakeReports) WriteReport(domain.ReportData, string, bool) (string, error) {
	f.writes++
	return f.path, nil
}

// connect wires a server and a client over the in-memory transport.
func connect(t *testing.T, deps Deps) *mcp.ClientSession {
	t.Helper()
	srv, err := New(deps, "test", slog.New(slog.DiscardHandler)).newMCPServer()
	if err != nil {
		t.Fatalf("newMCPServer() error = %v; want nil", err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("server Connect() error = %v; want nil", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatalf("client Connect() error = %v; want nil", err)
	}
	t.Cleanup(func() {
		if err := cs.Close(); err != nil {
			t.Logf("client Close() error = %v", err)
		}
		if err := ss.Close(); err != nil {
			t.Logf("server Close() error = %v", err)
		}
	})
	return cs
}

// validAttackArgs is one portfolio that passes domain.NewPortfolio.
func validAttackArgs() map[string]any {
	return map[string]any{
		"positions": []any{map[string]any{
			"symbol":       "AAPL",
			"quantity":     "10",
			"market_value": "1000",
			"currency":     "USD",
		}},
		"cash_usd":    "50",
		"fx_rate_ccl": "1762.00",
	}
}

// textOf returns the JSON text of a result.
func textOf(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("len(Content) = %d; want 1", len(res.Content))
	}
	txt, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("Content[0] is %T; want *mcp.TextContent", res.Content[0])
	}
	return txt.Text
}

// A result that is not valid JSON would break every host that parses it.
func TestRunAttackThenFindAntidote(t *testing.T) {
	t.Parallel()

	attacker := &fakeAttacker{result: domain.AttackResult{
		SchemaVersion:   domain.SchemaVersion,
		FXRateCCL:       decimal.RequireFromString("1762.00"),
		BaseCurrency:    domain.USD,
		WorstScenarioID: "us_tech_crash",
		Scenarios: []domain.ScenarioResult{{
			ID: "us_tech_crash", Name: "US tech crash",
			ImpactUSD: decimal.RequireFromString("-82"), ImpactARS: decimal.RequireFromString("-144484"),
			DrawdownUSD: -0.082, DrawdownARS: -0.082,
		}},
		SPOF: domain.SPOF{DominantFactor: domain.FactorUSTech, FDI: 0.72, FalseDiversification: true,
			CollapsingSymbols: []string{"AAPL"}},
	}}
	finder := fakeFinder{result: domain.AntidoteResult{
		SchemaVersion: domain.SchemaVersion,
		Status:        domain.StatusProposals,
		Proposals: []domain.Proposal{{
			Antidote: "GLD", SourceKind: domain.SourceNewMoney,
			AmountUSD:        decimal.RequireFromString("200"),
			TargetScenarioID: "us_tech_crash",
			Matrix:           []domain.MatrixRow{{ScenarioID: "us_tech_crash", DrawdownBefore: -0.082, DrawdownAfter: -0.041}},
		}},
	}}
	deps := Deps{
		Scenarios: fakeScenarios{scenarios: []domain.Scenario{{ID: "us_tech_crash", Name: "US tech crash"}}},
		Attacker:  attacker,
		Finder:    finder,
		Reports:   &fakeReports{},
	}
	cs := connect(t, deps)

	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools() error = %v; want nil", err)
	}
	if len(tools.Tools) != 4 {
		t.Fatalf("len(tools) = %d; want 4", len(tools.Tools))
	}

	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: toolRunAttack.name, Arguments: validAttackArgs()})
	if err != nil {
		t.Fatalf("CallTool(run_chaos_attack) error = %v; want nil", err)
	}
	if res.IsError {
		t.Fatalf("CallTool(run_chaos_attack) IsError = true; body = %s", textOf(t, res))
	}
	var attack domain.AttackResult
	if err = json.Unmarshal([]byte(textOf(t, res)), &attack); err != nil {
		t.Fatalf("attack result unmarshal error = %v; want nil", err)
	}
	if attack.WorstScenarioID != "us_tech_crash" {
		t.Errorf("WorstScenarioID = %q; want %q", attack.WorstScenarioID, "us_tech_crash")
	}

	args := validAttackArgs()
	args["mode"] = string(domain.ModeCashInjection)
	res, err = cs.CallTool(t.Context(), &mcp.CallToolParams{Name: toolFindAntidote.name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(find_antidote) error = %v; want nil", err)
	}
	if res.IsError {
		t.Fatalf("CallTool(find_antidote) IsError = true; body = %s", textOf(t, res))
	}
	var antidote domain.AntidoteResult
	if err = json.Unmarshal([]byte(textOf(t, res)), &antidote); err != nil {
		t.Fatalf("antidote result unmarshal error = %v; want nil", err)
	}
	if antidote.Status != domain.StatusProposals {
		t.Errorf("Status = %q; want %q", antidote.Status, domain.StatusProposals)
	}
}

// An empty portfolio must be rejected before the engine runs, with the field
// that the caller can fix.
func TestBadInputIsRejectedBeforeTheEngine(t *testing.T) {
	t.Parallel()

	attacker := &fakeAttacker{result: domain.AttackResult{SchemaVersion: domain.SchemaVersion}}
	cs := connect(t, Deps{Attacker: attacker, Scenarios: fakeScenarios{}, Finder: fakeFinder{}, Reports: &fakeReports{}})

	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: toolRunAttack.name, Arguments: map[string]any{
		"positions":   []any{},
		"fx_rate_ccl": "1762.00",
	}})
	if err != nil {
		t.Fatalf("CallTool() error = %v; want nil", err)
	}
	if !res.IsError {
		t.Fatal("CallTool() IsError = false; want true for an empty portfolio")
	}
	var body toolErrorPayload
	if err = json.Unmarshal([]byte(textOf(t, res)), &body); err != nil {
		t.Fatalf("error body unmarshal error = %v; want nil", err)
	}
	if body.Kind != kindInvalidInput {
		t.Errorf("kind = %q; want %q", body.Kind, kindInvalidInput)
	}
	if body.Field != "positions" {
		t.Errorf("field = %q; want %q", body.Field, "positions")
	}
	if attacker.calls != 0 {
		t.Errorf("attacker calls = %d; want 0", attacker.calls)
	}
}

// An unknown field must fail closed instead of being silently ignored.
func TestUnknownArgumentIsRejected(t *testing.T) {
	t.Parallel()

	cs := connect(t, Deps{Attacker: &fakeAttacker{}, Scenarios: fakeScenarios{}, Finder: fakeFinder{}, Reports: &fakeReports{}})
	args := validAttackArgs()
	args["scenario_id"] = "us_tech_crash"
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: toolRunAttack.name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool() error = %v; want nil", err)
	}
	if !res.IsError {
		t.Fatal("CallTool() IsError = false; want true for an unknown field")
	}
	var body toolErrorPayload
	if err = json.Unmarshal([]byte(textOf(t, res)), &body); err != nil {
		t.Fatalf("error body unmarshal error = %v; want nil", err)
	}
	if body.Kind != kindInvalidInput || body.Field != "arguments" {
		t.Errorf("kind, field = %q, %q; want %q, %q", body.Kind, body.Field, kindInvalidInput, "arguments")
	}
}

// The host relies on the kind to decide whether to retry, so each error class
// must map to its own kind instead of a generic failure.
func TestErrorKindMapping(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		err   error
		panic bool
		kind  string
		field string
	}{
		{name: "field error", err: &domain.FieldError{Field: "mode", Value: "X", Reason: "bad"}, kind: kindInvalidInput, field: "mode"},
		{name: "limit exceeded", err: domain.ErrLimitExceeded, kind: kindLimitExceeded},
		{name: "timeout", err: domain.ErrTimeout, kind: kindTimeout},
		{name: "canceled context", err: context.Canceled, kind: kindTimeout},
		{name: "internal error is not echoed", err: errors.New("symbol AAPL vanished"), kind: kindInternal},
		{name: "panic is recovered", panic: true, kind: kindInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			attacker := &fakeAttacker{err: tt.err, panics: tt.panic}
			cs := connect(t, Deps{Attacker: attacker, Scenarios: fakeScenarios{}, Finder: fakeFinder{}, Reports: &fakeReports{}})
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: toolRunAttack.name, Arguments: validAttackArgs()})
			if err != nil {
				t.Fatalf("CallTool() error = %v; want nil", err)
			}
			if !res.IsError {
				t.Fatal("CallTool() IsError = false; want true")
			}
			var body toolErrorPayload
			if err = json.Unmarshal([]byte(textOf(t, res)), &body); err != nil {
				t.Fatalf("error body unmarshal error = %v; want nil", err)
			}
			if body.Kind != tt.kind {
				t.Errorf("kind = %q; want %q", body.Kind, tt.kind)
			}
			if body.Field != tt.field {
				t.Errorf("field = %q; want %q", body.Field, tt.field)
			}
			if tt.kind == kindInternal && body.Message != "internal error" {
				t.Errorf("message = %q; want %q so no portfolio data leaks", body.Message, "internal error")
			}
		})
	}
}

// A host that reads the schema sends strings for money, so the schema must say
// string and the optional budget must be nullable.
func TestToolSchemasAdvertiseDecimalStrings(t *testing.T) {
	t.Parallel()

	cs := connect(t, Deps{Attacker: &fakeAttacker{}, Scenarios: fakeScenarios{}, Finder: fakeFinder{}, Reports: &fakeReports{}})
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools() error = %v; want nil", err)
	}
	byName := make(map[string]*mcp.Tool, len(tools.Tools))
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool
	}
	schema, ok := byName[toolRunAttack.name].InputSchema.(map[string]any)
	if !ok {
		t.Fatalf("InputSchema is %T; want map[string]any", byName[toolRunAttack.name].InputSchema)
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("properties is %T; want map[string]any", schema["properties"])
	}
	for _, field := range []string{"cash_ars", "cash_usd", "fx_rate_ccl"} {
		prop, isProp := props[field].(map[string]any)
		if !isProp {
			t.Fatalf("property %q is %T; want map[string]any", field, props[field])
		}
		if prop["type"] != "string" {
			t.Errorf("schema type of %q = %v; want string", field, prop["type"])
		}
	}
	reportSchema, ok := byName[toolGenerateReport.name].InputSchema.(map[string]any)
	if !ok {
		t.Fatalf("report InputSchema is %T; want map[string]any", byName[toolGenerateReport.name].InputSchema)
	}
	reportProps, ok := reportSchema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("report properties is %T; want map[string]any", reportSchema["properties"])
	}
	budget, ok := reportProps["max_budget_usd"].(map[string]any)
	if !ok {
		t.Fatalf("max_budget_usd is %T; want map[string]any", reportProps["max_budget_usd"])
	}
	typeList, isList := budget["type"].([]any)
	if !isList || len(typeList) != 2 || typeList[0] != "null" || typeList[1] != "string" {
		t.Errorf("max_budget_usd type = %v; want [null string]", budget["type"])
	}
}

// Over HTTP the report must not touch the filesystem, and a caller-supplied
// path must be rejected instead of ignored.
func TestReportHTTPModeWritesNoFile(t *testing.T) {
	t.Parallel()

	reports := &fakeReports{path: "/should/not/be/used", html: []byte("<html>ok</html>")}
	deps := Deps{
		Scenarios: fakeScenarios{},
		Attacker:  &fakeAttacker{result: domain.AttackResult{SchemaVersion: domain.SchemaVersion}},
		Finder:    fakeFinder{result: domain.AntidoteResult{SchemaVersion: domain.SchemaVersion, Status: domain.StatusNoHedgeNeeded}},
		Reports:   reports,
		Delivery:  DeliveryHTTP,
	}
	cs := connect(t, deps)

	args := validAttackArgs()
	args["mode"] = string(domain.ModeCashInjection)
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: toolGenerateReport.name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool() error = %v; want nil", err)
	}
	if res.IsError {
		t.Fatalf("CallTool() IsError = true; body = %s", textOf(t, res))
	}
	var out reportOut
	if err = json.Unmarshal([]byte(textOf(t, res)), &out); err != nil {
		t.Fatalf("report unmarshal error = %v; want nil", err)
	}
	if out.Delivery != deliveryInline {
		t.Errorf("delivery = %q; want %q", out.Delivery, deliveryInline)
	}
	if out.HTML != "<html>ok</html>" {
		t.Errorf("html = %q; want the rendered body", out.HTML)
	}
	if reports.writes != 0 {
		t.Errorf("file writes = %d; want 0 over HTTP", reports.writes)
	}

	args["output_path"] = "report.html"
	res, err = cs.CallTool(t.Context(), &mcp.CallToolParams{Name: toolGenerateReport.name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool() error = %v; want nil", err)
	}
	if !res.IsError {
		t.Fatal("CallTool() IsError = false; want true when output_path is sent over HTTP")
	}
}

// A delivery-mode mistake must fail before the engine runs, or a caller waits
// for a full stress test only to learn the field is not allowed.
func TestReportRejectsDeliveryFieldsBeforeRunning(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		delivery Delivery
		field    string
		value    any
	}{
		{name: "http takes no path", delivery: DeliveryHTTP, field: "output_path", value: "report.html"},
		{name: "http takes no force", delivery: DeliveryHTTP, field: "force", value: true},
		{name: "stdio needs a path", delivery: DeliveryStdio, field: "output_path", value: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			attacker := &fakeAttacker{result: domain.AttackResult{SchemaVersion: domain.SchemaVersion}}
			deps := Deps{
				Scenarios: fakeScenarios{},
				Attacker:  attacker,
				Finder:    fakeFinder{result: domain.AntidoteResult{SchemaVersion: domain.SchemaVersion, Status: domain.StatusNoHedgeNeeded}},
				Reports:   &fakeReports{},
				Delivery:  tt.delivery,
			}
			cs := connect(t, deps)
			args := validAttackArgs()
			args["mode"] = string(domain.ModeCashInjection)
			if tt.value != nil {
				args[tt.field] = tt.value
			}
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: toolGenerateReport.name, Arguments: args})
			if err != nil {
				t.Fatalf("CallTool() error = %v; want nil", err)
			}
			if !res.IsError {
				t.Fatal("CallTool() IsError = false; want true")
			}
			var body toolErrorPayload
			if err = json.Unmarshal([]byte(textOf(t, res)), &body); err != nil {
				t.Fatalf("error body unmarshal error = %v; want nil", err)
			}
			if body.Field != tt.field {
				t.Errorf("field = %q; want %q", body.Field, tt.field)
			}
			if attacker.calls != 0 {
				t.Errorf("attacker calls = %d; want 0 before a delivery error", attacker.calls)
			}
		})
	}
}

// A report above the inline ceiling must come back as the summary only, or a
// host would receive a tool result far larger than the contract allows.
func TestReportHTTPModeOmitsAnOversizedReport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		size     int
		delivery string
		hasHTML  bool
	}{
		{name: "at the ceiling", size: maxInlineReportBytes, delivery: deliveryInline, hasHTML: true},
		{name: "above the ceiling", size: maxInlineReportBytes + 1, delivery: deliveryOmitted, hasHTML: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			html := strings.Repeat("a", tt.size)
			deps := Deps{
				Scenarios: fakeScenarios{},
				Attacker:  &fakeAttacker{result: domain.AttackResult{SchemaVersion: domain.SchemaVersion}},
				Finder:    fakeFinder{result: domain.AntidoteResult{SchemaVersion: domain.SchemaVersion, Status: domain.StatusNoHedgeNeeded}},
				Reports:   &fakeReports{html: []byte(html)},
				Delivery:  DeliveryHTTP,
			}
			cs := connect(t, deps)
			args := validAttackArgs()
			args["mode"] = string(domain.ModeCashInjection)
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: toolGenerateReport.name, Arguments: args})
			if err != nil {
				t.Fatalf("CallTool() error = %v; want nil", err)
			}
			if res.IsError {
				t.Fatalf("CallTool() IsError = true; body = %s", textOf(t, res))
			}
			var out reportOut
			if err = json.Unmarshal([]byte(textOf(t, res)), &out); err != nil {
				t.Fatalf("report unmarshal error = %v; want nil", err)
			}
			if out.Delivery != tt.delivery {
				t.Errorf("delivery = %q; want %q", out.Delivery, tt.delivery)
			}
			if gotHTML := out.HTML != ""; gotHTML != tt.hasHTML {
				t.Errorf("html present = %v; want %v", gotHTML, tt.hasHTML)
			}
		})
	}
}

// Bug it catches: a host that only sees the tool list has no cue to run the
// whole analysis from a vague question, and nothing in the instructions would
// stop it from treating a proposal as an order.
func TestServerInstructionsCoverTheFlowAndTheConfirmationRule(t *testing.T) {
	t.Parallel()
	cs := connect(t, Deps{Attacker: &fakeAttacker{}, Scenarios: fakeScenarios{}, Finder: fakeFinder{}, Reports: &fakeReports{}})
	got := cs.InitializeResult().Instructions
	for _, want := range []string{toolRunAttack.name, toolFindAntidote.name, toolGenerateReport.name, "CASH_INJECTION", "ZERO_CASH_SWAP", "only after the user explicitly confirms"} {
		if !strings.Contains(got, want) {
			t.Errorf("InitializeResult().Instructions does not contain %q", want)
		}
	}
}
