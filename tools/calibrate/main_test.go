package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tizianno/chaos-iol/tools/calibrate/estimate"
	"github.com/tizianno/chaos-iol/tools/calibrate/pipeline"
	"github.com/tizianno/chaos-iol/tools/calibrate/proposal"
)

const (
	realCatalogDir = "../../internal/catalog/data"
	testKey        = "test-key-do-not-print"
)

var fixedNow = time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC)

// feed gives a synthetic weekly series for any ticker, with a frequency taken
// from its name, so the whole real catalog can run without a network.
type feed struct{ end time.Time }

func seedOf(s string) float64 {
	h := 0
	for _, r := range s {
		h = h*31 + int(r)
	}
	return float64(h % 997)
}

func (f feed) series(n int, level float64, ret func(k int) float64) []estimate.Point {
	lastFriday := f.end.AddDate(0, 0, -((int(f.end.Weekday()) - int(time.Friday) + 7) % 7))
	points := make([]estimate.Point, n)
	for k := 0; k < n; k++ {
		if k > 0 {
			level *= 1 + ret(k)
		}
		points[k] = estimate.Point{Date: lastFriday.AddDate(0, 0, -7*(n-1-k)), Value: level}
	}
	return points
}

func (f feed) DailyPrices(_ context.Context, ticker string, _, _ time.Time) ([]estimate.Point, error) {
	freq := 0.2 + seedOf(ticker)/997*2.5
	return f.series(420, 100, func(k int) float64 { return 0.03 * math.Sin(freq*float64(k)+seedOf(ticker)) }), nil
}

func (f feed) CCL(context.Context) ([]estimate.Point, error) {
	return f.series(420, 1000, func(k int) float64 { return 0.02*math.Cos(0.77*float64(k)) + 0.005 }), nil
}

func (f feed) CountryRisk(context.Context) ([]estimate.Point, error) {
	points := f.series(420, 0, func(int) float64 { return 0 })
	for k := range points {
		points[k].Value = 1000 + 80*math.Sin(0.31*float64(k))
	}
	return points, nil
}

// testDeps returns deps whose newData counts its calls and never touches the
// network.
func testDeps(calls *int) deps {
	return deps{
		getenv: func(k string) string {
			if k == envAPIKey {
				return testKey
			}
			return ""
		},
		now: func() time.Time { return fixedNow },
		newData: func(config) (pipeline.Data, error) {
			*calls++
			return feed{end: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)}, nil
		},
	}
}

// argsFor builds a valid command line, without the flags in remove, plus extra.
func argsFor(t *testing.T, extra []string, remove ...string) []string {
	t.Helper()
	dir := t.TempDir()
	defaults := [][2]string{
		{"--catalog-dir", realCatalogDir},
		{"--cache-dir", filepath.Join(dir, "cache")},
		{"--out-dir", filepath.Join(dir, "out")},
		{"--end", "2026-12-12"},
		{"--rates-factor-years", "0.25"},
		{"--money-market-years", "0.1"},
		{"--sovereign-duration-years", "3"},
		{"--min-interval", "0s"},
	}
	var out []string
	for _, kv := range defaults {
		if !slices.Contains(remove, kv[0]) {
			out = append(out, kv[0], kv[1])
		}
	}
	return append(out, extra...)
}

func parse(t *testing.T, args []string, key string) (config, error) {
	t.Helper()
	getenv := func(k string) string {
		if k == envAPIKey {
			return key
		}
		return ""
	}
	return parseFlags(args, getenv, func() time.Time { return fixedNow }, &bytes.Buffer{})
}

func TestParseFlags(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		extra   []string
		remove  []string
		key     string
		wantErr string
	}{
		{name: "valid", key: testKey},
		{name: "rates duration missing", key: testKey, remove: []string{"--rates-factor-years"}, wantErr: "--rates-factor-years is required"},
		{name: "money market duration missing", key: testKey, remove: []string{"--money-market-years"}, wantErr: "--money-market-years is required"},
		{name: "sovereign duration missing", key: testKey, remove: []string{"--sovereign-duration-years"}, wantErr: "--sovereign-duration-years is required"},
		{name: "sovereign duration zero", key: testKey, extra: []string{"--sovereign-duration-years", "0"}, wantErr: "sovereign duration"},
		{name: "windows not numbers", key: testKey, extra: []string{"--windows", "5,x"}, wantErr: "--windows"},
		{name: "windows repeated", key: testKey, extra: []string{"--windows", "5,5"}, wantErr: "repeated"},
		{name: "window too long", key: testKey, extra: []string{"--windows", "99"}, wantErr: "window of 99"},
		{name: "end not a date", key: testKey, extra: []string{"--end", "12/12/2026"}, wantErr: "--end"},
		{name: "no out dir", key: testKey, remove: []string{"--out-dir"}, wantErr: "--out-dir is required"},
		{name: "no api key", key: "", wantErr: envAPIKey},
		{name: "negative interval", key: testKey, extra: []string{"--min-interval", "-1s"}, wantErr: "--min-interval"},
		{name: "too many retries", key: testKey, extra: []string{"--max-retries", "11"}, wantErr: "--max-retries"},
		{name: "unexpected argument", key: testKey, extra: []string{"extra"}, wantErr: "unexpected argument"},
		{name: "unknown flag", key: testKey, extra: []string{"--nope"}, wantErr: "nope"},
		{name: "dry run needs no key and no out dir", key: "", extra: []string{"--dry-run"}, remove: []string{"--out-dir"}},
		// The cache directory of argsFor does not exist, whatever the machine has.
		{name: "offline without a cache", key: "", extra: []string{"--offline"}, wantErr: "--offline needs the cache"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := parse(t, argsFor(t, tt.extra, tt.remove...), tt.key)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("parseFlags error = %v; want none", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("parseFlags error = %v; want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestParseFlagsValues(t *testing.T) {
	t.Parallel()
	cfg, err := parse(t, argsFor(t, []string{"--windows", "5, 3,2", "--force"}), testKey)
	if err != nil {
		t.Fatalf("parseFlags: %v", err)
	}
	if !slices.Equal(cfg.windows, []int{5, 3, 2}) || cfg.end != time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC) ||
		cfg.apiKey != testKey || !cfg.force || cfg.ratesYears != 0.25 || cfg.moneyYears != 0.1 || cfg.sovYears != 3 {
		t.Errorf("config = %+v", cfg)
	}
	// Without --end the date is today, at midnight UTC.
	cfg, err = parse(t, argsFor(t, nil, "--end"), testKey)
	if err != nil || cfg.end != time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC) {
		t.Errorf("default end = %v, %v; want 2026-12-12", cfg.end, err)
	}
}

// Offline must not need the key, and without --end it must refuse: the cache is
// keyed by the dates of the run that filled it.
func TestParseFlagsOffline(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	cfg, err := parse(t, argsFor(t, []string{"--offline", "--cache-dir", cache}), "")
	if err != nil || !cfg.offline || cfg.apiKey != "" {
		t.Errorf("offline config = %+v, %v; want offline with no key", cfg, err)
	}
	_, err = parse(t, argsFor(t, []string{"--offline", "--cache-dir", cache}, "--end"), "")
	if err == nil || !strings.Contains(err.Error(), "--offline needs --end") {
		t.Errorf("offline without --end error = %v; want it to ask for --end", err)
	}
}

func TestExecuteUsageErrorsAndHelp(t *testing.T) {
	t.Parallel()
	var calls int
	var out, errOut bytes.Buffer
	if code := execute(context.Background(), argsFor(t, []string{"--nope"}), testDeps(&calls), &out, &errOut); code != exitUsage {
		t.Errorf("unknown flag exit code = %d; want %d", code, exitUsage)
	}
	if strings.Contains(errOut.String(), testKey) || strings.Contains(out.String(), testKey) {
		t.Error("the API key was printed")
	}
	errOut.Reset()
	if code := execute(context.Background(), []string{"-h"}, testDeps(&calls), &out, &errOut); code != exitOK {
		t.Errorf("-h exit code = %d; want 0", code)
	}
	if !strings.Contains(errOut.String(), "-dry-run") || !strings.Contains(errOut.String(), "-out-dir") {
		t.Errorf("help does not list the flags:\n%s", errOut.String())
	}
	if calls != 0 {
		t.Errorf("newData was called %d times", calls)
	}
}

func TestExecuteDryRunTouchesNothing(t *testing.T) {
	t.Parallel()
	var calls int
	args := argsFor(t, []string{"--dry-run"}, "--out-dir")
	var out, errOut bytes.Buffer
	if code := execute(context.Background(), args, testDeps(&calls), &out, &errOut); code != exitOK {
		t.Fatalf("exit code = %d; stderr: %s", code, errOut.String())
	}
	if calls != 0 {
		t.Error("a dry run built the data sources")
	}
	for _, want := range []string{"Dry run", "ASSET", "NVDA", "regression", "YPFD", "YPF", "same as GOOGL", "BRK-B", "Tiingo series", "ArgentinaDatos"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry run output misses %q:\n%s", want, out.String())
		}
	}
	// The cache directory is only created by a real run.
	cacheDir := args[slices.Index(args, "--cache-dir")+1]
	if _, err := os.Stat(cacheDir); err == nil {
		t.Error("a dry run created the cache directory")
	}
}

func TestExecuteFullRun(t *testing.T) {
	t.Parallel()
	var calls int
	args := argsFor(t, nil)
	outDir := args[slices.Index(args, "--out-dir")+1]
	var out, errOut bytes.Buffer
	if code := execute(context.Background(), args, testDeps(&calls), &out, &errOut); code != exitOK {
		t.Fatalf("exit code = %d; stderr: %s", code, errOut.String())
	}
	md := filepath.Join(outDir, "calibration-2026-12-12.md")
	js := filepath.Join(outDir, "calibration-2026-12-12.json")
	for _, p := range []string{md, js} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("output %s missing: %v", p, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s mode = %v; want 0600", p, info.Mode().Perm())
		}
		if !strings.Contains(out.String(), p) {
			t.Errorf("stdout does not name %s:\n%s", p, out.String())
		}
	}
	mdBytes, err := os.ReadFile(md)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	if !strings.HasPrefix(string(mdBytes), "# Calibration proposal") || !strings.Contains(string(mdBytes), "## Impact on the sample portfolios") {
		t.Errorf("report is incomplete:\n%.400s", mdBytes)
	}
	jsBytes, err := os.ReadFile(js)
	if err != nil {
		t.Fatalf("read proposal: %v", err)
	}
	var doc proposal.Document
	dec := json.NewDecoder(bytes.NewReader(jsBytes))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&doc); err != nil {
		t.Fatalf("decode proposal: %v", err)
	}
	assets, err := readAssets(realCatalogDir)
	if err != nil {
		t.Fatalf("readAssets: %v", err)
	}
	if doc.AsOf != "2026-12-12" || len(doc.Assets) != len(assets) || len(doc.Impact) == 0 {
		t.Errorf("document as_of %q, %d assets (want %d), %d impact rows", doc.AsOf, len(doc.Assets), len(assets), len(doc.Impact))
	}
	for _, s := range []string{out.String(), errOut.String(), string(mdBytes), string(jsBytes)} {
		if strings.Contains(s, testKey) {
			t.Fatal("the API key reached an output")
		}
	}
	if !strings.Contains(errOut.String(), "downloading QQQ") {
		t.Errorf("no progress on stderr:\n%s", errOut.String())
	}

	// A second run on the same date does not overwrite, and fails before it
	// downloads anything.
	before := calls
	errOut.Reset()
	if code := execute(context.Background(), args, testDeps(&calls), &out, &errOut); code != exitFailure {
		t.Errorf("second run exit code = %d; want %d", code, exitFailure)
	}
	if calls != before || !strings.Contains(errOut.String(), "already exists") || !strings.Contains(errOut.String(), "--force") {
		t.Errorf("second run: newData calls %d to %d, stderr %q; want no download and a hint about --force", before, calls, errOut.String())
	}
	if again, _ := os.ReadFile(md); !bytes.Equal(again, mdBytes) {
		t.Error("the second run changed the report")
	}

	// With --force it overwrites, and the same data give the same bytes.
	if code := execute(context.Background(), append(slices.Clone(args), "--force"), testDeps(&calls), &out, &errOut); code != exitOK {
		t.Fatalf("forced run exit code = %d; stderr: %s", code, errOut.String())
	}
	again, err := os.ReadFile(md)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	againJS, err := os.ReadFile(js)
	if err != nil {
		t.Fatalf("read proposal: %v", err)
	}
	if !bytes.Equal(again, mdBytes) || !bytes.Equal(againJS, jsBytes) {
		t.Error("two runs on the same data gave different files")
	}
}

// Bug it catches: a proposal written over the catalog. The check has to hold
// for a direct path, the directory itself, a link to it, and any checkout. The
// test works on a copy of the catalog, so a broken check cannot write into the
// repository.
func TestExecuteRefusesToWriteIntoTheCatalog(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join(realCatalogDir, assetsFile))
	if err != nil {
		t.Fatalf("read catalog: %v", err)
	}
	copyDir := filepath.Join(t.TempDir(), "catalog-copy")
	if err = os.MkdirAll(copyDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err = os.WriteFile(filepath.Join(copyDir, assetsFile), raw, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err = os.Symlink(copyDir, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	protected := filepath.Join(t.TempDir(), "internal", "catalog", "data", "out")
	tests := []struct {
		name   string
		outDir string
	}{
		{"inside the catalog", filepath.Join(copyDir, "out")},
		{"the catalog itself", copyDir},
		{"through a link", filepath.Join(link, "sub")},
		{"another checkout", protected},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var calls int
			var out, errOut bytes.Buffer
			args := argsFor(t, []string{"--catalog-dir", copyDir, "--out-dir", tt.outDir})
			if code := execute(context.Background(), args, testDeps(&calls), &out, &errOut); code != exitFailure {
				t.Errorf("exit code = %d; want %d", code, exitFailure)
			}
			if !strings.Contains(errOut.String(), "inside the catalog data") {
				t.Errorf("stderr = %q; want the refusal", errOut.String())
			}
			if calls != 0 {
				t.Error("data sources were built before the check")
			}
		})
	}
	for _, p := range []string{filepath.Join(copyDir, "out"), filepath.Join(copyDir, "sub"), protected} {
		if _, statErr := os.Stat(p); statErr == nil {
			t.Errorf("%s was created", p)
		}
	}
}

func TestWithin(t *testing.T) {
	t.Parallel()
	sep := string(filepath.Separator)
	tests := []struct {
		path, dir string
		want      bool
	}{
		{sep + "a" + sep + "b", sep + "a" + sep + "b", true},
		{sep + "a" + sep + "b" + sep + "c", sep + "a" + sep + "b", true},
		{sep + "a" + sep + "bc", sep + "a" + sep + "b", false},             // a shared prefix is not a parent
		{sep + "a" + sep + "b" + sep + "..x", sep + "a" + sep + "b", true}, // a name that starts with two dots is inside
		{sep + "a", sep + "a" + sep + "b", false},
		{sep + "x" + sep + "b", sep + "a" + sep + "b", false},
	}
	for _, tt := range tests {
		if got := within(tt.path, tt.dir); got != tt.want {
			t.Errorf("within(%q, %q) = %v; want %v", tt.path, tt.dir, got, tt.want)
		}
	}
}

// Bug it catches: a report that describes a catalog other than the one the
// engine runs. The impact analysis uses the embedded catalog, so the file read
// from disk must match it.
func TestExecuteRejectsAMismatchedCatalog(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join(realCatalogDir, assetsFile))
	if err != nil {
		t.Fatalf("read catalog: %v", err)
	}
	tests := []struct {
		name    string
		edit    func(string) string
		wantErr string
	}{
		{"a changed beta", func(s string) string { return strings.Replace(s, `"US_TECH": 1.45`, `"US_TECH": 1.46`, 1) }, "NVDA"},
		{"an unknown asset", func(s string) string {
			return strings.Replace(s, `"assets": [`, `"assets": [{"symbol": "ZZZZ", "name": "x", "class": "CEDEAR", "native_currency": "USD", "settlement": "24H", "liquidity_score": 0.5, "sensitivities": {}, "is_antidote": false},`, 1)
		}, "ZZZZ"},
		{"an unknown field", func(s string) string { return strings.Replace(s, `"version"`, `"surprise": 1, "version"`, 1) }, "surprise"},
		{"no assets", func(string) string { return `{"version":"1","reviewed_on":"x","source":"x","assets":[]}` }, "no assets"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			edited := tt.edit(string(raw))
			if edited == string(raw) {
				t.Fatal("the edit changed nothing")
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, assetsFile), []byte(edited), 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}
			var calls int
			var out, errOut bytes.Buffer
			args := argsFor(t, []string{"--catalog-dir", dir, "--dry-run"})
			if code := execute(context.Background(), args, testDeps(&calls), &out, &errOut); code != exitFailure {
				t.Errorf("exit code = %d; want %d", code, exitFailure)
			}
			if !strings.Contains(errOut.String(), tt.wantErr) {
				t.Errorf("stderr = %q; want it to mention %q", errOut.String(), tt.wantErr)
			}
		})
	}
	var calls int
	var out, errOut bytes.Buffer
	args := argsFor(t, []string{"--catalog-dir", filepath.Join(t.TempDir(), "missing"), "--dry-run"})
	if code := execute(context.Background(), args, testDeps(&calls), &out, &errOut); code != exitFailure {
		t.Errorf("missing catalog exit code = %d; want %d", code, exitFailure)
	}
}

// With --offline the HTTP client cannot reach the network, so a series that is
// not in the cache is an error and never a request.
func TestNewDataOfflineNeverRequests(t *testing.T) {
	t.Parallel()
	d, err := newData(config{offline: true, cacheDir: t.TempDir()})
	if err != nil {
		t.Fatalf("newData: %v", err)
	}
	end := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	if _, err := d.DailyPrices(context.Background(), "QQQ", end.AddDate(-5, 0, 0), end); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Errorf("DailyPrices offline error = %v; want an offline error", err)
	}
	if _, err := d.CCL(context.Background()); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Errorf("CCL offline error = %v; want an offline error", err)
	}
	if _, err := d.CountryRisk(context.Background()); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Errorf("CountryRisk offline error = %v; want an offline error", err)
	}
}

func TestNewDataOnlineNeedsAKey(t *testing.T) {
	t.Parallel()
	if _, err := newData(config{cacheDir: t.TempDir()}); err == nil {
		t.Error("newData without a key and not offline = nil error; want one")
	}
}

func TestReadAssetsRefusesAHugeFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	huge := bytes.Repeat([]byte(" "), maxCatalogBytes+1)
	if err := os.WriteFile(filepath.Join(dir, assetsFile), huge, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := readAssets(dir); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("readAssets(huge) error = %v; want a size error", err)
	}
}
