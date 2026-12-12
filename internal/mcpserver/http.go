package mcpserver

import (
	"crypto/sha256"
	"crypto/subtle"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// HTTP limits. TLS is terminated in front of us; the binary serves plain
// HTTP only.
const (
	// maxRequestBodyBytes caps one JSON-RPC request body.
	maxRequestBodyBytes = 1 << 20
	// maxInFlight bounds concurrent /mcp requests so a burst cannot exhaust
	// the host.
	maxInFlight = 16
)

// HTTPHandler serves the same four tools over Streamable HTTP. token enables
// bearer auth on /mcp; it is never logged or echoed.
func (s *Server) HTTPHandler(token string) (http.Handler, error) {
	srv, err := s.newMCPServer()
	if err != nil {
		return nil, err
	}
	mcpHandler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{
			Stateless:    true,
			JSONResponse: true,
			Logger:       s.logger,
			// Behind a proxy the proxy reaches us over loopback and the Host is
			// the public name, so the SDK check would reject every call. The
			// bearer token already stops a DNS rebinding page, so the check only
			// stays on when auth is off (local runs).
			DisableLocalhostProtection: token != "",
		},
	)

	var mcpRoute http.Handler = mcpHandler
	// Outermost runs first: auth, then the slot limit, then the body cap, so a
	// caller without the token can never take a slot.
	mcpRoute = limitBody(mcpRoute)
	mcpRoute = limitInFlight(mcpRoute)
	mcpRoute = requireBearer(token, mcpRoute)
	mcpRoute = s.logRequests(mcpRoute)

	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpRoute)
	mux.HandleFunc("/healthz", healthz)
	return mux, nil
}

// healthz answers the platform health check and needs no token.
func healthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "ok") // a failed health write has no caller to inform
}

// requireBearer rejects a missing or wrong token before any tool is reached.
// Both sides are hashed first so the comparison is constant time regardless of
// length. An empty token disables auth and must be an explicit decision in cmd.
func requireBearer(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	want := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "Bearer "
		header := r.Header.Get("Authorization")
		if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
			unauthorized(w)
			return
		}
		got := sha256.Sum256([]byte(header[len(prefix):]))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			unauthorized(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

// limitBody caps the request body. The MCP handler turns the resulting
// *http.MaxBytesError into 413.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
		}
		next.ServeHTTP(w, r)
	})
}

// limitInFlight rejects a request when every slot is busy.
func limitInFlight(next http.Handler) http.Handler {
	sem := make(chan struct{}, maxInFlight)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		default:
			w.Header().Set("Retry-After", "1")
			http.Error(w, "server busy", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// statusRecorder captures the status for the request log.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequests writes one line per request: no bodies, headers, query strings,
// remote addresses, or tokens.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := s.nextRequestID()
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.logger.Info("http request",
			"request_id", id,
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds())
	})
}
