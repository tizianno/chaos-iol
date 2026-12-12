package mcpserver

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// testToken is long enough for the config check cmd runs.
const testToken = "0123456789abcdef0123456789abcdef"

// newHTTPHandler builds the handler with fakes and no transport.
func newHTTPHandler(t *testing.T, token string) http.Handler {
	t.Helper()
	deps := Deps{
		Scenarios: fakeScenarios{scenarios: []domain.Scenario{{ID: "us_tech_crash", Name: "US tech crash"}}},
		Attacker:  &fakeAttacker{result: domain.AttackResult{SchemaVersion: domain.SchemaVersion}},
		Finder:    fakeFinder{result: domain.AntidoteResult{SchemaVersion: domain.SchemaVersion}},
		Reports:   &fakeReports{},
	}
	handler, err := New(deps, "test", slog.New(slog.DiscardHandler)).HTTPHandler(token)
	if err != nil {
		t.Fatalf("HTTPHandler() error = %v; want nil", err)
	}
	return handler
}

// toolsListBody is one valid JSON-RPC request.
const toolsListBody = `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`

// newMCPRequest builds a POST the streamable transport accepts.
func newMCPRequest(body string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	return req
}

// A host that lists tools must see decimal fields as strings, or it sends an
// object for money.
func TestHTTPToolsList(t *testing.T) {
	t.Parallel()

	handler := newHTTPHandler(t, testToken)
	req := newMCPRequest(toolsListBody)
	req.Header.Set("Authorization", "Bearer "+testToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				InputSchema struct {
					Properties map[string]struct {
						Type any `json:"type"`
					} `json:"properties"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response error = %v; want nil; body = %s", err, rec.Body.String())
	}
	if len(resp.Result.Tools) != 4 {
		t.Fatalf("len(tools) = %d; want 4", len(resp.Result.Tools))
	}
	for _, tool := range resp.Result.Tools {
		if tool.Name != toolRunAttack.name {
			continue
		}
		if got := tool.InputSchema.Properties["fx_rate_ccl"].Type; got != "string" {
			t.Errorf("fx_rate_ccl type = %v; want string", got)
		}
	}
}

// A missing or wrong token must never reach a tool.
func TestHTTPRejectsBadToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		header string
	}{
		{name: "missing", header: ""},
		{name: "wrong token", header: "Bearer " + strings.Repeat("b", 32)},
		{name: "wrong scheme", header: "Basic " + testToken},
		{name: "empty bearer", header: "Bearer "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			handler := newHTTPHandler(t, testToken)
			req := newMCPRequest(toolsListBody)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d; want %d", rec.Code, http.StatusUnauthorized)
			}
			if got := rec.Header().Get("WWW-Authenticate"); got != "Bearer" {
				t.Errorf("WWW-Authenticate = %q; want %q", got, "Bearer")
			}
		})
	}
}

// The platform health check must work before a token exists in the client.
func TestHTTPHealthzNeedsNoToken(t *testing.T) {
	t.Parallel()

	handler := newHTTPHandler(t, testToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want %d", rec.Code, http.StatusOK)
	}
	if rec.Body.String() != "ok" {
		t.Errorf("body = %q; want %q", rec.Body.String(), "ok")
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/healthz", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /healthz status = %d; want %d", rec.Code, http.StatusMethodNotAllowed)
	}
}

// A body over the cap must be refused before the engine sees it.
func TestHTTPRejectsOversizedBody(t *testing.T) {
	t.Parallel()

	handler := newHTTPHandler(t, testToken)
	huge := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"x","arguments":{"pad":"` +
		strings.Repeat("a", maxRequestBodyBytes+1) + `"}}}`
	req := newMCPRequest(huge)
	req.Header.Set("Authorization", "Bearer "+testToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d; want %d; body = %s", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
	}
}

// The stateless transport only accepts POST, so a GET must say so.
func TestHTTPGetMCPIsMethodNotAllowed(t *testing.T) {
	t.Parallel()

	handler := newHTTPHandler(t, testToken)
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+testToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d; want %d", rec.Code, http.StatusMethodNotAllowed)
	}
}

// blockingAttacker holds every run until release is closed.
type blockingAttacker struct {
	started chan struct{}
	release chan struct{}
}

func (b *blockingAttacker) Run(ctx context.Context, _ domain.Portfolio, _ domain.AttackRequest) (domain.AttackResult, error) {
	b.started <- struct{}{}
	select {
	case <-b.release:
	case <-ctx.Done():
	}
	return domain.AttackResult{SchemaVersion: domain.SchemaVersion}, nil
}

// Without the token a caller must get 401 even when every slot is busy;
// otherwise anyone can lock real clients out with 503.
func TestHTTPUnauthenticatedRequestNeverUsesASlot(t *testing.T) {
	attacker := &blockingAttacker{started: make(chan struct{}, maxInFlight), release: make(chan struct{})}
	deps := Deps{
		Scenarios: fakeScenarios{scenarios: []domain.Scenario{{ID: "us_tech_crash", Name: "US tech crash"}}},
		Attacker:  attacker,
		Finder:    fakeFinder{},
		Reports:   &fakeReports{},
	}
	handler, err := New(deps, "test", slog.New(slog.DiscardHandler)).HTTPHandler(testToken)
	if err != nil {
		t.Fatalf("HTTPHandler() error = %v; want nil", err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	const attackBody = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"run_chaos_attack","arguments":` +
		`{"positions":[{"symbol":"SPY","quantity":"1","market_value":"100","currency":"USD"}],"fx_rate_ccl":"1000"}}}`
	post := func(token string) (int, error) {
		req, reqErr := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(attackBody))
		if reqErr != nil {
			return 0, reqErr
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, doErr := srv.Client().Do(req)
		if doErr != nil {
			return 0, doErr
		}
		defer resp.Body.Close()
		return resp.StatusCode, nil
	}

	var wg sync.WaitGroup
	for range maxInFlight {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if code, postErr := post(testToken); postErr != nil || code != http.StatusOK {
				t.Errorf("slow authenticated request = %d, %v; want 200", code, postErr)
			}
		}()
	}
	for range maxInFlight {
		select {
		case <-attacker.started:
		case <-time.After(10 * time.Second):
			close(attacker.release)
			t.Fatal("authenticated requests did not reach the attacker; slots are not filled")
		}
	}

	if code, postErr := post(""); postErr != nil || code != http.StatusUnauthorized {
		t.Errorf("request without token = %d, %v; want %d", code, postErr, http.StatusUnauthorized)
	}
	if code, postErr := post(testToken); postErr != nil || code != http.StatusServiceUnavailable {
		t.Errorf("authenticated request with full slots = %d, %v; want %d", code, postErr, http.StatusServiceUnavailable)
	}

	close(attacker.release)
	wg.Wait()
}

// postFromProxy sends tools/list to a real loopback server, the way a hosting
// proxy does: the connection is local and the Host is a public name. A
// ResponseRecorder has no local address, so it cannot reproduce this.
func postFromProxy(t *testing.T, token, bearer string) int {
	t.Helper()
	srv := httptest.NewServer(newHTTPHandler(t, token))
	t.Cleanup(srv.Close)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(toolsListBody))
	if err != nil {
		t.Fatalf("NewRequest() error = %v; want nil", err)
	}
	req.Host = "chaos-iol.example.com"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST /mcp error = %v; want nil", err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

// Bug it catches: the deployed server answered 403 "invalid Host header" to
// every call, because the SDK saw a loopback connection with a public Host.
func TestHTTPAcceptsPublicHostBehindProxyWithToken(t *testing.T) {
	t.Parallel()
	if got := postFromProxy(t, testToken, testToken); got != http.StatusOK {
		t.Errorf("POST /mcp with public Host and valid token = %d; want %d", got, http.StatusOK)
	}
	if got := postFromProxy(t, testToken, "wrong-token-wrong-token-wrong-token"); got != http.StatusUnauthorized {
		t.Errorf("POST /mcp with public Host and wrong token = %d; want %d", got, http.StatusUnauthorized)
	}
}

// Without a token the rebinding check stays on, so a page on another origin
// cannot reach a local server that has no auth.
func TestHTTPKeepsHostCheckWhenAuthIsOff(t *testing.T) {
	t.Parallel()
	if got := postFromProxy(t, "", ""); got != http.StatusForbidden {
		t.Errorf("POST /mcp with public Host and no auth = %d; want %d", got, http.StatusForbidden)
	}
}
