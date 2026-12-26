// Command chaos-iol stress-tests a portfolio and proposes hedges. It runs as
// an MCP server over stdio or Streamable HTTP (serve) or as an offline CLI.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/tizianno/chaos-iol/internal/adapters/fixtures"
	"github.com/tizianno/chaos-iol/internal/antidote"
	"github.com/tizianno/chaos-iol/internal/catalog"
	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
	"github.com/tizianno/chaos-iol/internal/mcpserver"
	"github.com/tizianno/chaos-iol/internal/report"
)

// version is set at build time with -ldflags.
var version = "dev"

// Exit codes.
const (
	exitOK      = 0
	exitRuntime = 1
	exitUsage   = 2
)

// HTTP server limits. TLS is terminated by the platform in front of us.
const (
	httpReadHeaderTimeout = 5 * time.Second
	httpReadTimeout       = 15 * time.Second
	httpWriteTimeout      = 30 * time.Second
	httpIdleTimeout       = 60 * time.Second
	httpMaxHeaderBytes    = 16 << 10
	httpShutdownGrace     = 10 * time.Second
	// minTokenLength is the shortest bearer token the server accepts.
	minTokenLength = 32
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is the whole CLI, testable without os.Exit. Exit codes: 0 success,
// 1 runtime error, 2 usage or invalid input.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: chaos-iol serve|attack|scenarios|version")
		return exitUsage
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(stdout, version)
		return exitOK
	case "scenarios":
		return runScenarios(args[1:], stdout, stderr)
	case "attack":
		return runAttack(ctx, args[1:], stdout, stderr)
	case "serve":
		return runServe(ctx, args[1:], stderr)
	default:
		fmt.Fprintf(stderr, "chaos-iol: unknown subcommand %q\n", args[0])
		return exitUsage
	}
}

// config is loaded once per command, flags first and then the environment.
type config struct {
	Timeout   time.Duration
	Workers   int
	ReportDir string
	LogLevel  slog.Level
}

// defaultConfig reads the environment defaults. A flag may override them.
func defaultConfig(getenv func(string) string) (config, error) {
	cfg := config{
		Timeout:   5 * time.Second,
		Workers:   runtime.GOMAXPROCS(0),
		ReportDir: filepath.Join(os.TempDir(), "chaos-iol"),
		LogLevel:  slog.LevelInfo,
	}
	if v := getenv("CHAOS_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return config{}, fmt.Errorf("CHAOS_TIMEOUT %q: %w", v, err)
		}
		cfg.Timeout = d
	}
	if v := getenv("CHAOS_REPORT_DIR"); v != "" {
		cfg.ReportDir = v
	}
	if v := getenv("CHAOS_LOG_LEVEL"); v != "" {
		level, err := parseLogLevel(v)
		if err != nil {
			return config{}, err
		}
		cfg.LogLevel = level
	}
	return cfg, nil
}

// registerConfig adds the flags that override the environment.
func registerConfig(fs *flag.FlagSet, cfg *config) {
	fs.DurationVar(&cfg.Timeout, "timeout", cfg.Timeout, "per-run timeout")
	fs.IntVar(&cfg.Workers, "workers", cfg.Workers, "parallel scenario workers")
	fs.StringVar(&cfg.ReportDir, "report-dir", cfg.ReportDir, "directory for HTML reports")
	fs.Func("log-level", "log level: debug, info, warn, or error", func(v string) error {
		level, err := parseLogLevel(v)
		if err != nil {
			return err
		}
		cfg.LogLevel = level
		return nil
	})
}

func validateConfig(cfg config) error {
	if cfg.Timeout <= 0 {
		return fmt.Errorf("timeout must be positive; got %s", cfg.Timeout)
	}
	if cfg.Workers <= 0 {
		return fmt.Errorf("workers must be positive; got %d", cfg.Workers)
	}
	if cfg.ReportDir == "" {
		return errors.New("report dir must not be empty")
	}
	return nil
}

func parseLogLevel(v string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("log level %q: must be debug, info, warn, or error", v)
	}
}

// runScenarios prints the scenario ids and names in catalog order, or with
// --json the whole list with its shocks, the same JSON as list_chaos_scenarios.
func runScenarios(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("chaos-iol scenarios", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the scenarios with their shocks as JSON")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "chaos-iol scenarios: unexpected argument %q\n", fs.Arg(0))
		return exitUsage
	}
	cat, err := catalog.Load()
	if err != nil {
		fmt.Fprintf(stderr, "chaos-iol scenarios: load catalog: %v\n", err)
		return exitRuntime
	}
	scenarios := cat.Scenarios()
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err = enc.Encode(domain.ScenarioList{SchemaVersion: domain.SchemaVersion, Scenarios: scenarios}); err != nil {
			fmt.Fprintf(stderr, "chaos-iol scenarios: encode: %v\n", err)
			return exitRuntime
		}
		return exitOK
	}
	for _, sc := range scenarios {
		fmt.Fprintf(stdout, "%s\t%s\n", sc.ID, sc.Name)
	}
	return exitOK
}

// parseScenarioIDs reads the value of --scenarios: ids separated by commas.
// Spaces around an id are ignored. An empty id is an error, so a stray comma
// is not silently dropped.
func parseScenarioIDs(value string) ([]string, error) {
	parts := strings.Split(value, ",")
	ids := make([]string, 0, len(parts))
	for _, part := range parts {
		id := strings.TrimSpace(part)
		if id == "" {
			return nil, fmt.Errorf("--scenarios %q has an empty id", value)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// runAttack stress-tests one synthetic fixture and prints the result.
// It runs no hedge search, so it never needs a hedge mode.
func runAttack(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	file, isFile := stdout.(*os.File)
	return attack(ctx, args, os.Stdin, stdout, stderr, isFile && isTerminal(file))
}

// attack is runAttack with the standard input and the terminal check given by
// the caller, so a test can feed a portfolio and say whether the output is a
// terminal.
func attack(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, isTTY bool) int {
	cfg, cfgErr := defaultConfig(os.Getenv)
	if cfgErr != nil {
		fmt.Fprintf(stderr, "chaos-iol attack: %v\n", cfgErr)
		return exitUsage
	}
	fs := flag.NewFlagSet("chaos-iol attack", flag.ContinueOnError)
	fs.SetOutput(stderr)
	registerConfig(fs, &cfg)
	fixture := fs.String("fixture", "", "synthetic portfolio name")
	file := fs.String("file", "", "path of a portfolio in JSON (the format of examples/tech-heavy.json)")
	useStdin := fs.Bool("stdin", false, "read a portfolio in JSON from the standard input")
	asJSON := fs.Bool("json", false, "print the attack result as JSON")
	scenarioList := fs.String("scenarios", "", "comma-separated scenario ids to run (default: all; see the scenarios command)")
	noColor := fs.Bool("no-color", false, "never use color (also off when NO_COLOR is set, TERM is dumb, or the output is not a terminal)")
	ascii := fs.Bool("ascii", false, "draw the bars with # and + (automatic when TERM is dumb or the locale is not UTF-8)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if err := validateConfig(cfg); err != nil {
		fmt.Fprintf(stderr, "chaos-iol attack: %v\n", err)
		return exitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "chaos-iol attack: unexpected argument %q\n", fs.Arg(0))
		return exitUsage
	}
	raw, err := loadPortfolio(*fixture, *file, *useStdin, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "chaos-iol attack: %v\n", err)
		return exitUsage
	}
	p, err := domain.NewPortfolio(raw)
	if err != nil {
		fmt.Fprintf(stderr, "chaos-iol attack: %v\n", err)
		return exitUsage
	}
	var ids []string
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "scenarios" {
			ids, err = parseScenarioIDs(*scenarioList)
		}
	})
	if err != nil {
		fmt.Fprintf(stderr, "chaos-iol attack: %v\n", err)
		return exitUsage
	}
	req, err := domain.NewAttackRequest(domain.AttackRequest{ScenarioIDs: ids})
	if err != nil {
		fmt.Fprintf(stderr, "chaos-iol attack: %v\n", err)
		return exitUsage
	}

	logger := newLogger(stderr, cfg.LogLevel)
	cat, err := catalog.Load()
	if err != nil {
		logger.Error("load catalog", "error", err)
		return exitRuntime
	}
	eng := engine.New(cat.Scenarios(), cat, cfg.Timeout, cfg.Workers, logger)
	res, err := eng.Run(ctx, p, req)
	if errors.Is(err, domain.ErrUnknownScenario) {
		fmt.Fprintf(stderr, "chaos-iol attack: %v; available: %s\n", err, scenarioIDs(cat.Scenarios()))
		return exitUsage
	}
	if err != nil {
		logger.Error("run attack", "error", err)
		return exitRuntime
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err = enc.Encode(res); err != nil {
			logger.Error("encode result", "error", err)
			return exitRuntime
		}
		return exitOK
	}
	opts := terminalOptions(isTTY, os.Getenv, *noColor, *ascii)
	text, err := report.RenderTerminal(domain.ReportData{Attack: res}, opts)
	if err != nil {
		logger.Error("render terminal report", "error", err)
		return exitRuntime
	}
	if _, err := fmt.Fprint(stdout, text); err != nil {
		logger.Error("write report", "error", err)
		return exitRuntime
	}
	return exitOK
}

// runServe serves MCP over stdio, or over Streamable HTTP when an address or
// PORT is given. In HTTP mode stdin is never read.
func runServe(ctx context.Context, args []string, stderr io.Writer) int {
	cfg, cfgErr := defaultConfig(os.Getenv)
	if cfgErr != nil {
		fmt.Fprintf(stderr, "chaos-iol serve: %v\n", cfgErr)
		return exitUsage
	}
	fs := flag.NewFlagSet("chaos-iol serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	registerConfig(fs, &cfg)
	httpAddr := fs.String("http", "", "serve Streamable HTTP on ADDR instead of stdio")
	noAuth := fs.Bool("http-no-auth", false, "serve HTTP without a bearer token; insecure")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if err := validateConfig(cfg); err != nil {
		fmt.Fprintf(stderr, "chaos-iol serve: %v\n", err)
		return exitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "chaos-iol serve: unexpected argument %q\n", fs.Arg(0))
		return exitUsage
	}
	addr, token, err := httpSettings(*httpAddr, *noAuth, os.Getenv)
	if err != nil {
		fmt.Fprintf(stderr, "chaos-iol serve: %v\n", err)
		return exitUsage
	}

	logger := newLogger(stderr, cfg.LogLevel)
	server, err := newMCPServer(cfg, logger, addr != "")
	if err != nil {
		logger.Error("start server", "error", err)
		return exitRuntime
	}

	if addr == "" {
		if err := server.Run(ctx); err != nil {
			if errors.Is(err, context.Canceled) {
				return exitOK
			}
			logger.Error("serve stdio", "error", err)
			return exitRuntime
		}
		return exitOK
	}
	if token == "" {
		logger.Warn("serving HTTP without authentication; anyone who reaches the URL can call the tools")
	}
	return serveHTTP(ctx, server, addr, token, logger)
}

// httpSettings decides the HTTP mode, its address, and its token. --http wins
// over PORT; an insecure start must be explicit.
func httpSettings(flagAddr string, noAuth bool, getenv func(string) string) (addr, token string, err error) {
	addr = flagAddr
	if addr == "" {
		if port := getenv("PORT"); port != "" {
			addr = ":" + port
		}
	}
	if addr == "" {
		return "", "", nil
	}
	token = getenv("CHAOS_HTTP_TOKEN")
	if noAuth && token != "" {
		return "", "", errors.New("--http-no-auth cannot be combined with CHAOS_HTTP_TOKEN")
	}
	if !noAuth {
		if token == "" {
			return "", "", errors.New("CHAOS_HTTP_TOKEN is required for HTTP; use --http-no-auth only for a local test")
		}
		if len(token) < minTokenLength {
			return "", "", fmt.Errorf("CHAOS_HTTP_TOKEN must be at least %d characters", minTokenLength)
		}
	}
	return addr, token, nil
}

// newMCPServer loads the catalog once and wires engine, optimizer, report
// writer, and MCP tools.
func newMCPServer(cfg config, logger *slog.Logger, httpDelivery bool) (*mcpserver.Server, error) {
	cat, err := catalog.Load()
	if err != nil {
		return nil, fmt.Errorf("load catalog: %w", err)
	}
	eng := engine.New(cat.Scenarios(), cat, cfg.Timeout, cfg.Workers, logger)
	delivery := mcpserver.DeliveryStdio
	sink := reportSink{}
	if httpDelivery {
		// The hosted server returns the HTML inline and must not open the
		// report directory at all.
		delivery = mcpserver.DeliveryHTTP
	} else {
		writer, werr := report.NewWriter(cfg.ReportDir)
		if werr != nil {
			return nil, fmt.Errorf("open report directory: %w", werr)
		}
		sink.writer = writer
	}
	return mcpserver.New(mcpserver.Deps{
		Scenarios: cat,
		Attacker:  eng,
		Finder:    antidote.New(eng, cat, cat.Antidotes(), logger),
		Reports:   sink,
		Delivery:  delivery,
	}, version, logger), nil
}

// reportSink adapts the report package to the interface mcpserver owns.
type reportSink struct {
	writer *report.Writer
}

func (r reportSink) RenderHTML(data domain.ReportData) ([]byte, error) {
	return report.RenderHTML(data)
}

func (r reportSink) WriteReport(data domain.ReportData, name string, force bool) (string, error) {
	if r.writer == nil {
		return "", errors.New("report files are not available in HTTP mode")
	}
	html, err := report.RenderHTML(data)
	if err != nil {
		return "", err
	}
	return r.writer.Write(name, html, force)
}

// serveHTTP runs the HTTP server and drains it on shutdown.
func serveHTTP(ctx context.Context, server *mcpserver.Server, addr, token string, logger *slog.Logger) int {
	handler, err := server.HTTPHandler(token)
	if err != nil {
		logger.Error("build http handler", "error", err)
		return exitRuntime
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
		MaxHeaderBytes:    httpMaxHeaderBytes,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	logger.Info("serving streamable http", "addr", addr)

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), httpShutdownGrace)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("shutdown", "error", err)
			return exitRuntime
		}
		if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server", "error", err)
			return exitRuntime
		}
		return exitOK
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server", "error", err)
			return exitRuntime
		}
		return exitOK
	}
}

func newLogger(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level}))
}

// scenarioIDs lists the ids of the scenarios, in catalog order, for an error
// message.
func scenarioIDs(scenarios []domain.Scenario) string {
	ids := make([]string, len(scenarios))
	for i, sc := range scenarios {
		ids[i] = sc.ID
	}
	return strings.Join(ids, ", ")
}

// loadPortfolio returns the portfolio from the one source the user named: a
// synthetic fixture, a file, or the standard input. Naming none or several is an
// error.
func loadPortfolio(fixture, file string, useStdin bool, stdin io.Reader) (domain.RawPortfolio, error) {
	named := 0
	for _, set := range []bool{fixture != "", file != "", useStdin} {
		if set {
			named++
		}
	}
	switch {
	case named == 0:
		return domain.RawPortfolio{}, errors.New("one of --fixture, --file or --stdin is required")
	case named > 1:
		return domain.RawPortfolio{}, errors.New("use only one of --fixture, --file and --stdin")
	case file != "":
		return readPortfolioFile(file)
	case useStdin:
		return readPortfolio(stdin)
	}
	raw, ok := fixtures.Get(fixture)
	if !ok {
		return domain.RawPortfolio{}, fmt.Errorf("unknown fixture %q; available: %s", fixture, strings.Join(fixtures.Names(), ", "))
	}
	return raw, nil
}
