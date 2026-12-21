// Command calibrate proposes new betas for the catalog from historical data.
//
// It is a development tool, outside the chaos-iol binary. It downloads series
// when a person runs it, and writes a report and a JSON proposal to a directory
// of the person's choice. It never changes the catalog: adopting a proposal is a
// separate, reviewed change.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tizianno/chaos-iol/internal/adapters/fixtures"
	"github.com/tizianno/chaos-iol/internal/catalog"
	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/report"
	"github.com/tizianno/chaos-iol/tools/calibrate/pipeline"
	"github.com/tizianno/chaos-iol/tools/calibrate/plan"
	"github.com/tizianno/chaos-iol/tools/calibrate/proposal"
	"github.com/tizianno/chaos-iol/tools/calibrate/source"
)

const (
	defaultCatalogDir = "internal/catalog/data"
	assetsFile        = "assets_byma.json"
	// maxCatalogBytes bounds the assets file that is read.
	maxCatalogBytes = 4 << 20
	// protectedPath is the directory the tool never writes into, wherever the
	// checkout is.
	protectedPath = "internal/catalog/data"
	envAPIKey     = "TIINGO_API_KEY"

	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

type config struct {
	catalogDir  string
	cacheDir    string
	outDir      string
	end         time.Time
	windows     []int
	ratesYears  float64
	moneyYears  float64
	sovYears    float64
	minInterval time.Duration
	maxRetries  int
	offline     bool
	dryRun      bool
	force       bool
	apiKey      string
}

func (c config) params() pipeline.Params {
	return pipeline.Params{
		End:                    c.end,
		Windows:                c.windows,
		RatesFactorYears:       c.ratesYears,
		MoneyMarketYears:       c.moneyYears,
		SovereignDurationYears: c.sovYears,
	}
}

// deps are the parts of the environment that tests replace.
type deps struct {
	getenv  func(string) string
	now     func() time.Time
	newData func(config) (pipeline.Data, error)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := execute(ctx, os.Args[1:], deps{getenv: os.Getenv, now: time.Now, newData: newData}, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// execute parses the flags and runs. It returns the exit code: 0 on success, 1
// when the run fails, and 2 for a usage error.
func execute(ctx context.Context, args []string, d deps, stdout, stderr io.Writer) int {
	cfg, err := parseFlags(args, d.getenv, d.now, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	if err != nil {
		fmt.Fprintf(stderr, "calibrate: %v\n", err)
		return exitUsage
	}
	if err := run(ctx, cfg, d.newData, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "calibrate: %v\n", err)
		return exitFailure
	}
	return exitOK
}

func parseFlags(args []string, getenv func(string) string, now func() time.Time, stderr io.Writer) (config, error) {
	fs := flag.NewFlagSet("calibrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cfg config
	var windows, end string
	fs.StringVar(&cfg.catalogDir, "catalog-dir", defaultCatalogDir, "directory with assets_byma.json, read only")
	fs.StringVar(&cfg.cacheDir, "cache-dir", "", "where downloaded series are kept, outside the repo (default: the user cache directory)")
	fs.StringVar(&cfg.outDir, "out-dir", "", "directory for the report and the proposal (required, except with --dry-run)")
	fs.StringVar(&end, "end", "", "last day of the data, YYYY-MM-DD (default: today; required with --offline)")
	fs.StringVar(&windows, "windows", "5,3,2", "window lengths in years; the first is the base and gives the proposal")
	fs.Float64Var(&cfg.ratesYears, "rates-factor-years", 0, "duration of the instrument behind ARS_RATES, in years (required)")
	fs.Float64Var(&cfg.moneyYears, "money-market-years", 0, "duration of a peso money market fund, in years (required)")
	fs.Float64Var(&cfg.sovYears, "sovereign-duration-years", 0, "modified duration of AR_SOVEREIGN, in years (required)")
	fs.DurationVar(&cfg.minInterval, "min-interval", 2*time.Second, "shortest time between two requests")
	fs.IntVar(&cfg.maxRetries, "max-retries", 3, "times a request is repeated after a 429")
	fs.BoolVar(&cfg.offline, "offline", false, "use only the cache; no request is made")
	fs.BoolVar(&cfg.dryRun, "dry-run", false, "check the catalog and the flags, list what would be downloaded, and stop")
	fs.BoolVar(&cfg.force, "force", false, "overwrite the output files of the same date")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if fs.NArg() > 0 {
		return config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	for _, name := range []string{"rates-factor-years", "money-market-years", "sovereign-duration-years"} {
		if !set[name] {
			return config{}, fmt.Errorf("--%s is required: the report states every duration it used, so none has a default", name)
		}
	}

	var err error
	if cfg.windows, err = parseWindows(windows); err != nil {
		return config{}, err
	}
	switch {
	case set["end"]:
		if cfg.end, err = time.Parse(time.DateOnly, end); err != nil {
			return config{}, fmt.Errorf("--end %q is not a date YYYY-MM-DD", end)
		}
	case cfg.offline:
		// The cache is keyed by the dates asked for, so a different end date
		// would find nothing.
		return config{}, errors.New("--offline needs --end, the same date as the run that filled the cache")
	default:
		n := now().UTC()
		cfg.end = time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	}
	if err := cfg.params().Validate(); err != nil {
		return config{}, err
	}
	if cfg.minInterval < 0 {
		return config{}, errors.New("--min-interval must not be negative")
	}
	if cfg.maxRetries < 0 || cfg.maxRetries > 10 {
		return config{}, errors.New("--max-retries must be between 0 and 10")
	}
	if !cfg.dryRun && cfg.outDir == "" {
		return config{}, errors.New("--out-dir is required")
	}
	if cfg.cacheDir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return config{}, fmt.Errorf("no user cache directory (%v); set --cache-dir", err)
		}
		cfg.cacheDir = filepath.Join(base, "chaos-iol-calibrate")
	}
	if cfg.offline {
		if info, err := os.Stat(cfg.cacheDir); err != nil || !info.IsDir() {
			return config{}, fmt.Errorf("--offline needs the cache of an earlier run, and %s is not a directory", cfg.cacheDir)
		}
	}
	if !cfg.dryRun && !cfg.offline {
		if cfg.apiKey = getenv(envAPIKey); cfg.apiKey == "" {
			return config{}, fmt.Errorf("%s is not set", envAPIKey)
		}
	}
	return cfg, nil
}

func parseWindows(s string) ([]int, error) {
	var out []int
	for _, part := range strings.Split(s, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("--windows %q is not a list of whole years", s)
		}
		out = append(out, n)
	}
	return out, nil
}

func run(ctx context.Context, cfg config, newData func(config) (pipeline.Data, error), stdout, stderr io.Writer) error {
	cat, err := catalog.Load()
	if err != nil {
		return fmt.Errorf("load the embedded catalog: %w", err)
	}
	assets, err := readAssets(cfg.catalogDir)
	if err != nil {
		return err
	}
	if err = checkAgainstEmbedded(assets, cat); err != nil {
		return err
	}
	if cfg.dryRun {
		describe(stdout, plan.Build(assets), cfg)
		return nil
	}

	// Everything that can fail cheaply is checked before the first download.
	if err = checkOutDir(cfg.outDir, cfg.catalogDir); err != nil {
		return err
	}
	names := outputNames(cfg.end)
	if !cfg.force {
		for _, n := range names {
			if _, statErr := os.Lstat(filepath.Join(cfg.outDir, n)); statErr == nil {
				return fmt.Errorf("%s already exists in %s; use --force to overwrite it", n, cfg.outDir)
			}
		}
	}
	portfolios, err := samplePortfolios()
	if err != nil {
		return err
	}
	data, err := newData(cfg)
	if err != nil {
		return err
	}

	params := cfg.params()
	params.Progress = func(msg string) { fmt.Fprintln(stderr, msg) }
	res, err := pipeline.Run(ctx, data, assets, cat.Scenarios(), params)
	if err != nil {
		return err
	}
	impact, err := proposal.Impact(ctx, cat, res.Entries, portfolios)
	if err != nil {
		return err
	}

	rep := proposal.Report{AsOf: cfg.end, Assumptions: res.Assumptions, Entries: res.Entries, Impact: impact, Episodes: res.Episodes}
	doc, err := proposal.NewDocument(cfg.end, res.Assumptions, res.Entries, impact).Marshal()
	if err != nil {
		return err
	}
	return writeOutputs(cfg, names, []byte(rep.Markdown()), doc, stdout)
}

func outputNames(end time.Time) [2]string {
	date := end.Format(time.DateOnly)
	return [2]string{"calibration-" + date + ".md", "calibration-" + date + ".json"}
}

// writeOutputs writes both files through the confined writer: it opens the
// directory as a root, creates files with O_EXCL and mode 0600, and never
// follows a link out of it.
func writeOutputs(cfg config, names [2]string, markdown, jsonDoc []byte, stdout io.Writer) (err error) {
	w, err := report.NewWriter(cfg.outDir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	for i, content := range [][]byte{markdown, jsonDoc} {
		path, werr := w.Write(names[i], content, cfg.force)
		if werr != nil {
			return werr
		}
		fmt.Fprintln(stdout, path)
	}
	return nil
}

func readAssets(dir string) ([]domain.AssetProfile, error) {
	path := filepath.Join(dir, assetsFile)
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("read the catalog assets: %w", err)
	}
	if info.Size() > maxCatalogBytes {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, maxCatalogBytes)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the catalog assets: %w", err)
	}
	var file struct {
		Version    string                `json:"version"`
		ReviewedOn string                `json:"reviewed_on"`
		Source     string                `json:"source"`
		Assets     []domain.AssetProfile `json:"assets"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if len(file.Assets) == 0 {
		return nil, fmt.Errorf("%s has no assets", path)
	}
	return file.Assets, nil
}

// checkAgainstEmbedded makes sure the assets file read from disk is the one the
// engine was built with. The impact analysis runs the embedded catalog, so a
// different file would make the report describe two different catalogs.
func checkAgainstEmbedded(assets []domain.AssetProfile, cat *catalog.Catalog) error {
	for _, a := range assets {
		p := cat.Resolve(a.Symbol)
		if p.Resolution != domain.ResolvedCatalog || !maps.Equal(p.Sensitivities, a.Sensitivities) {
			return fmt.Errorf("asset %s in --catalog-dir differs from the embedded catalog; use internal/catalog/data of this checkout and rebuild", a.Symbol)
		}
	}
	return nil
}

func samplePortfolios() ([]proposal.NamedPortfolio, error) {
	var out []proposal.NamedPortfolio
	for _, name := range fixtures.Names() {
		raw, ok := fixtures.Get(name)
		if !ok {
			return nil, fmt.Errorf("fixture %q is listed but missing", name)
		}
		p, err := domain.NewPortfolio(raw)
		if err != nil {
			return nil, fmt.Errorf("fixture %q: %w", name, err)
		}
		out = append(out, proposal.NamedPortfolio{Name: name, Portfolio: p})
	}
	return out, nil
}

// describe prints what a real run would do, for --dry-run.
func describe(w io.Writer, targets []plan.Target, cfg config) {
	fmt.Fprintf(w, "Dry run: nothing is downloaded and nothing is written.\n\n")
	fmt.Fprintf(w, "Data up to %s, windows of %v years, cache in %s.\n\n", cfg.end.Format(time.DateOnly), cfg.windows, cfg.cacheDir)
	fmt.Fprintf(w, "%-10s %-11s %s\n", "ASSET", "METHOD", "SERIES")
	for _, t := range targets {
		series := t.Ticker
		if t.Method == plan.MethodAlias {
			series = "same as " + t.AliasOf
		}
		fmt.Fprintf(w, "%-10s %-11s %s\n", t.Symbol, t.Method, series)
	}
	tickers := pipeline.Tickers(targets)
	fmt.Fprintf(w, "\n%d Tiingo series: %s.\n", len(tickers), strings.Join(tickers, ", "))
	fmt.Fprintf(w, "Plus the CCL dollar and country risk from ArgentinaDatos.\n")
}

// checkOutDir refuses to write into the catalog, wherever the output directory
// points: directly, through a link, or in any checkout.
func checkOutDir(out, catalogDir string) error {
	absOut, err := resolve(out)
	if err != nil {
		return fmt.Errorf("--out-dir: %w", err)
	}
	absCatalog, err := resolve(catalogDir)
	if err != nil {
		return fmt.Errorf("--catalog-dir: %w", err)
	}
	if within(absOut, absCatalog) || strings.Contains(filepath.ToSlash(absOut)+"/", "/"+protectedPath+"/") {
		return fmt.Errorf("--out-dir %s is inside the catalog data; a proposal is never written there", out)
	}
	return nil
}

// resolve makes a path absolute and follows the links of its existing part, so
// that a link to the catalog cannot hide it.
func resolve(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	rest := ""
	for cur := abs; ; cur = filepath.Dir(cur) {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, os.ErrNotExist) || cur == filepath.Dir(cur) {
			return "", err
		}
		rest = filepath.Join(filepath.Base(cur), rest)
	}
}

// within reports whether path is dir or inside it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// data joins the two sources into the one interface the pipeline uses.
type data struct {
	*source.Tiingo
	*source.ArgentinaDatos
}

// newData builds the real sources. With --offline the HTTP client cannot reach
// the network at all, so a missing cache entry is an error and never a request.
func newData(cfg config) (pipeline.Data, error) {
	opts := source.Options{CacheDir: cfg.cacheDir, MinInterval: cfg.minInterval, MaxRetries: cfg.maxRetries}
	token := cfg.apiKey
	if cfg.offline {
		opts.HTTPClient = &http.Client{Transport: offlineTransport{}}
		token = "unused-offline-placeholder" // never sent: the transport refuses every request
	}
	tiingo, err := source.NewTiingo(source.TiingoBaseURL, token, opts)
	if err != nil {
		return nil, err
	}
	argentina, err := source.NewArgentinaDatos(source.ArgentinaDatosBaseURL, opts)
	if err != nil {
		return nil, err
	}
	return data{tiingo, argentina}, nil
}

type offlineTransport struct{}

func (offlineTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("offline: the response is not in the cache")
}
