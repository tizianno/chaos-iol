package source

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const secretToken = "tiingo-secret-token-123"

const tiingoBody = `[
  {"date":"2024-01-02T00:00:00.000Z","adjClose":100.5},
  {"date":"2024-01-03T00:00:00.000Z","adjClose":null},
  {"date":"2024-01-04T00:00:00.000Z","adjClose":0},
  {"date":"2024-01-05T00:00:00.000Z","adjClose":102.25}
]`

var (
	rangeStart = time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	rangeEnd   = time.Date(2024, time.January, 31, 0, 0, 0, 0, time.UTC)
)

// countingServer answers every request with handler and counts the requests.
func countingServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func newTiingo(t *testing.T, baseURL string, o Options) *Tiingo {
	t.Helper()
	c, err := NewTiingo(baseURL, secretToken, o)
	if err != nil {
		t.Fatalf("NewTiingo() error = %v; want nil", err)
	}
	return c
}

// Bug it catches: a token in the URL (it would reach the cache key and any
// error), a wrong path or date range, and prices that are not the adjusted ones.
func TestTiingo_RequestAndParsing(t *testing.T) {
	t.Parallel()
	var gotPath, gotQuery, gotAuth string
	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotAuth = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(tiingoBody))
	})
	points, err := newTiingo(t, srv.URL, Options{}).DailyPrices(context.Background(), "NVDA", rangeStart, rangeEnd)
	if err != nil {
		t.Fatalf("DailyPrices() error = %v; want nil", err)
	}
	if gotPath != "/tiingo/daily/NVDA/prices" || gotQuery != "endDate=2024-01-31&startDate=2024-01-01" {
		t.Errorf("request = %s?%s; want /tiingo/daily/NVDA/prices?endDate=2024-01-31&startDate=2024-01-01", gotPath, gotQuery)
	}
	if gotAuth != "Token "+secretToken || strings.Contains(gotQuery, secretToken) {
		t.Errorf("Authorization = %q, query = %q; want the token in the header only", gotAuth, gotQuery)
	}
	// A null price and a zero price are left out.
	if len(points) != 2 || points[0].Value != 100.5 || points[1].Value != 102.25 || points[1].Date.Day() != 5 {
		t.Errorf("DailyPrices() = %v; want the two valid days, 100.5 and 102.25", points)
	}
}

// Bug it catches: a ticker from the configuration that escapes the path of the
// URL or of the cache.
func TestTiingo_RejectsBadTickersBeforeAnyRequest(t *testing.T) {
	t.Parallel()
	srv, hits := countingServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) })
	c := newTiingo(t, srv.URL, Options{})
	for _, ticker := range []string{"", "../etc/passwd", "A/B", "NVDA?x=1", "A B", "WAYTOOLONGTICKER", "-X"} {
		if _, err := c.DailyPrices(context.Background(), ticker, rangeStart, rangeEnd); err == nil {
			t.Errorf("DailyPrices(%q) error = nil; want an error", ticker)
		}
	}
	if hits.Load() != 0 {
		t.Errorf("%d requests were sent for invalid tickers; want 0", hits.Load())
	}
}

func TestNewTiingo_RejectsAnEmptyToken(t *testing.T) {
	t.Parallel()
	if _, err := NewTiingo(TiingoBaseURL, "", Options{}); err == nil {
		t.Error("NewTiingo(empty token) error = nil; want an error that names TIINGO_API_KEY")
	} else if !strings.Contains(err.Error(), "TIINGO_API_KEY") {
		t.Errorf("NewTiingo(empty token) error = %v; want it to name TIINGO_API_KEY", err)
	}
}

// Bug it catches: a second run that downloads everything again, and a cache
// entry for one date range served for another.
func TestCache_ServesTheSameRequestFromDiskOnly(t *testing.T) {
	t.Parallel()
	srv, hits := countingServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(tiingoBody)) })
	dir := t.TempDir()
	first := newTiingo(t, srv.URL, Options{CacheDir: dir})
	if _, err := first.DailyPrices(context.Background(), "NVDA", rangeStart, rangeEnd); err != nil {
		t.Fatalf("first DailyPrices() error = %v; want nil", err)
	}
	// A new client over the same directory is a second run of the tool.
	second := newTiingo(t, srv.URL, Options{CacheDir: dir})
	if _, err := second.DailyPrices(context.Background(), "NVDA", rangeStart, rangeEnd); err != nil {
		t.Fatalf("second DailyPrices() error = %v; want nil", err)
	}
	if hits.Load() != 1 {
		t.Errorf("%d requests for the same series; want 1, the second from the cache", hits.Load())
	}
	if _, err := second.DailyPrices(context.Background(), "NVDA", rangeStart, rangeEnd.AddDate(0, 0, 1)); err != nil {
		t.Fatalf("other range DailyPrices() error = %v; want nil", err)
	}
	if hits.Load() != 2 {
		t.Errorf("%d requests after asking for another range; want 2", hits.Load())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir() error = %v; want nil", err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.Mode().Perm() != 0o600 || strings.HasPrefix(e.Name(), "tmp-") {
			t.Errorf("cache entry %s: mode %v, error %v; want 0600 and no temporary files left", e.Name(), info.Mode().Perm(), err)
		}
	}
}

// Bug it catches: a burst of requests that gets the key blocked, and a pause
// applied to a response that came from the cache.
func TestPacing_WaitsBetweenNetworkRequestsOnly(t *testing.T) {
	t.Parallel()
	srv, _ := countingServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) })
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	var waits []time.Duration
	c := newTiingo(t, srv.URL, Options{
		CacheDir:    t.TempDir(),
		MinInterval: 2 * time.Second,
		Now:         func() time.Time { return now },
		Sleep:       func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil },
	})
	for _, ticker := range []string{"AAA", "BBB", "AAA"} { // the third is cached
		if _, err := c.DailyPrices(context.Background(), ticker, rangeStart, rangeEnd); err != nil {
			t.Fatalf("DailyPrices(%s) error = %v; want nil", ticker, err)
		}
	}
	if len(waits) != 1 || waits[0] != 2*time.Second {
		t.Errorf("waits = %v; want one wait of 2s, before the second network request", waits)
	}
}

// Bug it catches: giving up on the first 429, or retrying forever.
func TestRetry_AfterTooManyRequests(t *testing.T) {
	t.Parallel()
	var sleeps []time.Duration
	sleep := func(_ context.Context, d time.Duration) error { sleeps = append(sleeps, d); return nil }

	var attempts atomic.Int32
	srv, hits := countingServer(t, func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) <= 2 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(tiingoBody))
	})
	points, err := newTiingo(t, srv.URL, Options{MaxRetries: 3, Sleep: sleep}).DailyPrices(context.Background(), "NVDA", rangeStart, rangeEnd)
	if err != nil || len(points) != 2 {
		t.Fatalf("DailyPrices() = %v, %v; want the prices after two retries", points, err)
	}
	if hits.Load() != 3 || len(sleeps) != 2 || sleeps[0] != 7*time.Second {
		t.Errorf("hits %d, sleeps %v; want 3 requests and two waits of 7s", hits.Load(), sleeps)
	}

	always, alwaysHits := countingServer(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	if _, err := newTiingo(t, always.URL, Options{MaxRetries: 2, Sleep: sleep}).DailyPrices(context.Background(), "NVDA", rangeStart, rangeEnd); err == nil {
		t.Error("DailyPrices() error = nil after endless 429s; want an error")
	}
	if alwaysHits.Load() != 3 {
		t.Errorf("%d requests with 2 retries; want 3", alwaysHits.Load())
	}
}

// Bug it catches: the key printed in an error, which would end up in a terminal
// log or a pasted report.
func TestErrors_NeverContainTheToken(t *testing.T) {
	t.Parallel()
	srv, _ := countingServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"Invalid token ` + secretToken + `"}`))
	})
	_, err := newTiingo(t, srv.URL, Options{}).DailyPrices(context.Background(), "NVDA", rangeStart, rangeEnd)
	if err == nil {
		t.Fatal("DailyPrices() error = nil on a 401; want an error")
	}
	if strings.Contains(err.Error(), secretToken) || !strings.Contains(err.Error(), "401") {
		t.Errorf("error = %q; want the status 401 and no token", err)
	}
}

// Bug it catches: a response that fills the disk or memory, and a redirect that
// sends the token to another host.
func TestFetch_RefusesHugeResponsesAndForeignRedirects(t *testing.T) {
	t.Parallel()
	big, _ := countingServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(strings.Repeat("x", 500))) })
	if _, err := newTiingo(t, big.URL, Options{MaxBytes: 100}).DailyPrices(context.Background(), "NVDA", rangeStart, rangeEnd); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("DailyPrices(big response) error = %v; want a size error", err)
	}

	var leaked atomic.Int32
	other, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked.Add(1)
		}
		_, _ = w.Write([]byte("[]"))
	})
	redirecting, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/steal", http.StatusFound)
	})
	if _, err := newTiingo(t, redirecting.URL, Options{}).DailyPrices(context.Background(), "NVDA", rangeStart, rangeEnd); err == nil {
		t.Error("DailyPrices(redirect to another host) error = nil; want it refused")
	}
	if leaked.Load() != 0 {
		t.Error("the token was sent to another host after a redirect")
	}
}

// Bug it catches: a wrong field name, a day with no price counted as a price,
// and a buy/sell average used when only one side exists.
func TestArgentinaDatos_CCLAndCountryRisk(t *testing.T) {
	t.Parallel()
	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/cotizaciones/dolares/contadoconliqui":
			_, _ = w.Write([]byte(`[
              {"moneda":"USD","casa":"contadoconliqui","fecha":"2024-01-02","compra":1000,"venta":1010},
              {"moneda":"USD","casa":"contadoconliqui","fecha":"2024-01-03","compra":null,"venta":1020},
              {"moneda":"USD","casa":"contadoconliqui","fecha":"2024-01-04","compra":1030,"venta":null},
              {"moneda":"USD","casa":"contadoconliqui","fecha":"2024-01-05","compra":null,"venta":null}
            ]`))
		case "/v1/finanzas/indices/riesgo-pais":
			_, _ = w.Write([]byte(`[{"fecha":"2024-01-02","valor":1900},{"fecha":"2024-01-03","valor":null},{"fecha":"2024-01-04","valor":1850.5}]`))
		default:
			http.NotFound(w, r)
		}
	})
	a, err := NewArgentinaDatos(srv.URL, Options{})
	if err != nil {
		t.Fatalf("NewArgentinaDatos() error = %v; want nil", err)
	}
	ccl, err := a.CCL(context.Background())
	if err != nil || len(ccl) != 3 || ccl[0].Value != 1005 || ccl[1].Value != 1020 || ccl[2].Value != 1030 {
		t.Errorf("CCL() = %v, %v; want 1005 (average), 1020 (sell only), 1030 (buy only), and the empty day left out", ccl, err)
	}
	risk, err := a.CountryRisk(context.Background())
	if err != nil || len(risk) != 2 || risk[0].Value != 1900 || risk[1].Value != 1850.5 {
		t.Errorf("CountryRisk() = %v, %v; want 1900 and 1850.5, with the null day left out", risk, err)
	}
}

// roundTripFunc is a transport that fails on demand.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Bug it catches: a transport error that carries the token (a proxy that echoes
// request headers, for example) and prints it in the terminal.
func TestErrors_FromTheTransportNeverContainTheToken(t *testing.T) {
	t.Parallel()
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("proxy failed for header Authorization: Token " + secretToken)
	})}
	_, err := newTiingo(t, "http://example.invalid", Options{HTTPClient: client}).DailyPrices(context.Background(), "NVDA", rangeStart, rangeEnd)
	if err == nil {
		t.Fatal("DailyPrices() error = nil on a transport failure; want an error")
	}
	if strings.Contains(err.Error(), secretToken) || !strings.Contains(err.Error(), "[redacted]") {
		t.Errorf("error = %q; want it with the token replaced by [redacted]", err)
	}
}
