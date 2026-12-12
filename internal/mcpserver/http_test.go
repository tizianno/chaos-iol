package mcpserver

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
