package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/health"
	"nilswitt.dev/tmd-kit/instance"
	"nilswitt.dev/tmd-units/internal/config"
	"nilswitt.dev/tmd-units/internal/usecase/settings"
)

// TestRoutes checks that the route table builds (Gin panics on a conflict)
// and routes as the ServeMux before it did. The requests carry no token, so
// a guarded route answers 401 from the auth middleware without touching the
// auth service.
func TestRoutes(t *testing.T) {
	t.Parallel()

	cfg := &config.Config{}
	cfg.OIDC.Issuer = "https://idp.example"
	s := &Server{cfg: cfg, settings: &settings.Service{}, osmand: newOsmAndLimits()}
	h := s.Handler(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}},
		health.NewReadiness("i1"), health.NewStatus(buildinfo.Get(), "i1"))

	tests := []struct {
		method, path string
		want         int
		wantBody     string
	}{
		{http.MethodGet, unitsPath, http.StatusUnauthorized, `"unauthorized"`},
		{http.MethodGet, "/api/units/csv", http.StatusUnauthorized, ""},
		{http.MethodGet, "/api/units/positions", http.StatusUnauthorized, ""},
		{http.MethodGet, "/api/units/events", http.StatusUnauthorized, ""},
		{http.MethodGet, notificationEventsPath, http.StatusUnauthorized, ""},
		{http.MethodPost, "/api/notification-receivers", http.StatusUnauthorized, ""},
		{http.MethodGet, "/api/units/7", http.StatusUnauthorized, ""},
		{http.MethodGet, "/api/units/7/notifications", http.StatusUnauthorized, ""},
		{http.MethodPost, "/api/units/7/notifications", http.StatusUnauthorized, ""},
		{http.MethodPost, "/api/units/7/alarms", http.StatusUnauthorized, ""},
		{http.MethodGet, "/api/units/7/tracking-keys", http.StatusUnauthorized, ""},
		{http.MethodPost, "/api/units/7/tracking-keys", http.StatusUnauthorized, ""},
		{http.MethodDelete, "/api/units/7/tracking-keys/k1", http.StatusUnauthorized, ""},
		// The tracking apps' endpoint is public; a report without an ID is refused
		// before any key is looked up, and HEAD must not store one.
		{http.MethodGet, osmandPath, http.StatusBadRequest, `"error"`},
		{http.MethodPost, osmandPath, http.StatusBadRequest, ""},
		{http.MethodHead, osmandPath, http.StatusNotFound, ""},
		{http.MethodPost, "/api/units/7/status-requests/5/acknowledge", http.StatusUnauthorized, ""},
		{http.MethodPatch, "/api/units/7", http.StatusUnauthorized, ""},
		{http.MethodDelete, "/api/users/3/api-keys/k1", http.StatusUnauthorized, ""},
		{http.MethodPut, "/api/settings", http.StatusUnauthorized, ""},
		{http.MethodGet, mePath, http.StatusUnauthorized, ""},
		// tmd-kit's token routes; the old per-user ones are gone.
		{http.MethodGet, tokensPath, http.StatusUnauthorized, ""},
		{http.MethodPost, "/api/service-accounts/api/tokens", http.StatusUnauthorized, ""},
		{http.MethodGet, "/api/users/3/tokens", http.StatusNotFound, bodyNotFound},
		{http.MethodGet, "/ui-config", http.StatusOK, `"issuer":"https://idp.example"`},
		{http.MethodPost, "/api/auth/backchannel-logout", http.StatusBadRequest, `"invalid_request"`},
		// Password sign-in and the server-side SSO flow are gone.
		{http.MethodPost, "/api/auth/login", http.StatusNotFound, bodyNotFound},
		{http.MethodGet, "/api/auth/oidc/login", http.StatusNotFound, bodyNotFound},
		{http.MethodPost, usersPath, http.StatusNotFound, bodyNotFound},
		{http.MethodGet, "/api/version", http.StatusOK, `"version"`},
		{http.MethodHead, "/api/version", http.StatusOK, ""},
		{http.MethodGet, "/health", http.StatusOK, `"ok"`},
		{http.MethodGet, "/ready", http.StatusOK, `"ready"`},
		{http.MethodGet, "/api/status", http.StatusOK, `"instance"`},
		// Removed in favour of /health.
		{http.MethodGet, "/api/health", http.StatusNotFound, bodyNotFound},
		// The ServeMux's "/api/" catch-all answered a JSON 404 to unknown
		// API paths and to known ones with another method.
		{http.MethodGet, "/api/nope", http.StatusNotFound, bodyNotFound},
		{http.MethodPatch, usersPath, http.StatusNotFound, bodyNotFound},
		{http.MethodGet, "/api/units/", http.StatusNotFound, bodyNotFound},
		{http.MethodGet, "/units/7", http.StatusOK, "<!doctype html>"},
		{http.MethodGet, "/", http.StatusOK, "<!doctype html>"},
	}
	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, nil))

			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}

			if !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Errorf("body = %q, want it to contain %q", rec.Body.String(), tc.wantBody)
			}

			if rec.Header().Get("Content-Security-Policy") == "" {
				t.Error("security headers missing")
			}
		})
	}
}

// TestRoutesPathValues checks that handlers still read Gin's parameters,
// unescaped, with r.PathValue.
func TestRoutesPathValues(t *testing.T) {
	t.Parallel()

	engine := newEngine()

	var got [2]string

	routeGroup{engine}.post("/api/units/:id/status-requests/:code/acknowledge", func(_ http.ResponseWriter, r *http.Request) {
		got = [2]string{r.PathValue("id"), r.PathValue("code")}
	})

	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/units/a%2Fb/status-requests/5/acknowledge", nil))

	if got != [2]string{"a/b", "5"} {
		t.Errorf("path values = %q, want [a/b 5]", got)
	}
}

// TestFromMiddleware checks that a middleware that answers stops the chain,
// and that one that passes hands its request on.
func TestFromMiddleware(t *testing.T) {
	t.Parallel()

	type key struct{}

	engine := newEngine()
	engine.GET("/stop", fromMiddleware(func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	}), func(*gin.Context) { t.Error("chain went on after the middleware answered") })
	engine.GET("/pass", fromMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), key{}, "v")))
		})
	}), func(c *gin.Context) { c.String(http.StatusOK, "%v", c.Request.Context().Value(key{})) })

	for path, want := range map[string]string{"/stop": "", "/pass": "v"} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

		if rec.Body.String() != want {
			t.Errorf("%s: body = %q, want %q", path, rec.Body.String(), want)
		}
	}
}

// TestWebSocketBehindGin dials a WebSocket through the request log and Gin,
// as /api/units/events runs: Gin's writer hijacks through the log's
// recorder.
func TestWebSocketBehindGin(t *testing.T) {
	t.Parallel()

	engine := newEngine()
	routeGroup{engine}.get("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}

		_ = conn.Close(websocket.StatusNormalClosure, "")
	})

	srv := httptest.NewServer(logRequests(engine))
	defer srv.Close()

	conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", nil) //nolint:bodyclose // websocket.Dial handles the response body
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	_ = conn.CloseNow()
}

func TestRoutes_ReadOnlyCache(t *testing.T) {
	t.Parallel()

	cfg := &config.Config{Instance: instance.Config{Role: instance.RoleCache}}
	s := &Server{
		cfg: cfg, settings: &settings.Service{}, osmand: newOsmAndLimits(),
		replica: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }),
	}
	h := s.Handler(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}},
		health.NewReadiness("i1"), health.NewStatus(buildinfo.Get(), "i1"))

	for _, tt := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, unitsPath, http.StatusUnauthorized},
		{http.MethodPost, unitsPath, http.StatusForbidden},
		{http.MethodPost, tokensPath, http.StatusForbidden},
		{http.MethodPost, "/api/auth/backchannel-logout", http.StatusForbidden},
		// A report is a write with GET.
		{http.MethodGet, osmandPath + "?id=k&lat=1&lon=2", http.StatusNotFound},
		{http.MethodPost, osmandPath, http.StatusForbidden},
		{http.MethodGet, instance.Path + "/batches", http.StatusTeapot},
		{http.MethodGet, "/", http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, http.NoBody))

		if rec.Code != tt.want {
			t.Errorf("%s %s = %d, want %d", tt.method, tt.path, rec.Code, tt.want)
		}
	}
}

func TestAuthFailuresLimited(t *testing.T) {
	t.Parallel()

	s, _, _ := newDBServer(t)
	s.cfg.AuthFailures.PerMinute = 2
	h := s.Handler(fstest.MapFS{}, health.NewReadiness("i1"), health.NewStatus(buildinfo.Get(), "i1"))
	valid := issueToken(t, s, "service:limits")

	for _, tt := range []struct {
		name, token string
		want        int
	}{
		{"valid", valid, http.StatusOK},
		{"first guess", "guess-1", http.StatusUnauthorized},
		{"second guess", "guess-2", http.StatusUnauthorized},
		{"third guess", "guess-3", http.StatusTooManyRequests},
		{"valid again", valid, http.StatusOK},
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, unitsPath, nil)
		req.Header.Set("Authorization", "Bearer "+tt.token)

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != tt.want {
			t.Errorf("%s: status = %d, want %d (%s)", tt.name, rec.Code, tt.want, rec.Body)
		}
	}
}
