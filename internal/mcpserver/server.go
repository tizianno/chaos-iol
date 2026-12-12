// Package mcpserver exposes the four chaos-iol tools over MCP. It imports only
// domain; cmd wires the concrete engine, optimizer, catalog, and report types
// into the small interfaces below.
package mcpserver

import (
	"context"
	"errors"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tizianno/chaos-iol/internal/domain"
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
	WriteReport(data domain.ReportData, name string, force bool) (string, error)
}

// Deps are the collaborators the server calls.
type Deps struct {
	Scenarios ScenarioLister
	Attacker  Attacker
	Finder    Finder
	Reports   ReportWriter
}

// Server is the MCP server over stdio.
type Server struct {
	deps    Deps
	version string
	logger  *slog.Logger
}

// New builds a server. version is reported to MCP clients.
func New(deps Deps, version string, logger *slog.Logger) *Server {
	return &Server{deps: deps, version: version, logger: logger}
}

// Run serves MCP over stdio until the context ends or stdin closes.
func (s *Server) Run(ctx context.Context) error {
	srv := mcp.NewServer(&mcp.Implementation{Name: "chaos-iol", Version: s.version}, nil)
	_ = srv
	_ = &mcp.StdioTransport{}
	return errors.New("not implemented")
}
