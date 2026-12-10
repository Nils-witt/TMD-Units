package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

// logRequests wraps the ResponseWriter; the upgrade must still reach the
// underlying connection.
func TestLogRequestsAllowsWebSocketUpgrade(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(logRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}

		_ = conn.Close(websocket.StatusNormalClosure, "")
	})))
	defer srv.Close()

	conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil) //nolint:bodyclose // websocket.Dial handles the response body
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	_ = conn.CloseNow()
}

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()

	h := securityHeaders(func() string { return "" }, nil, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	for _, path := range []string{"/", "/api/health"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

		for _, name := range []string{"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy"} {
			if rec.Header().Get(name) == "" {
				t.Errorf("%s: header %s missing", path, name)
			}
		}
	}
}

func TestContentSecurityPolicyAllowsMapOrigin(t *testing.T) {
	t.Parallel()

	if csp := contentSecurityPolicy("", nil); strings.Contains(csp, "example.com") {
		t.Errorf("unset: %s", csp)
	}

	csp := contentSecurityPolicy("https://tiles.example.com", nil)
	for _, directive := range []string{"img-src", "connect-src"} {
		i := strings.Index(csp, directive)
		if i < 0 || !strings.Contains(csp[i:i+strings.Index(csp[i:], ";")], "https://tiles.example.com") {
			t.Errorf("%s does not allow the map origin: %s", directive, csp)
		}
	}
}

// The web UI fetches the provider's discovery document and redeems its
// tokens there.
func TestContentSecurityPolicyAllowsProviders(t *testing.T) {
	t.Parallel()

	csp := contentSecurityPolicy("", []string{"https://idp.example", "https://login.example"})

	i := strings.Index(csp, "connect-src")
	connectSrc := csp[i : i+strings.Index(csp[i:], ";")]

	for _, origin := range []string{"'self'", "https://idp.example", "https://login.example"} {
		if !strings.Contains(connectSrc, origin) {
			t.Errorf("connect-src lacks %s: %s", origin, connectSrc)
		}
	}
}
