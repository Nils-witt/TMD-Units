// Package http is the HTTP API, its auth and the embedded SPA: one Gin
// engine routing to plain http.Handlers (see gin.go), behind CORS, the
// security headers, the request log and the trusted-proxy client IP.
package http

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"nilswitt.dev/tmd-kit/tokens/apitoken"

	"nilswitt.dev/tmd-units/internal/config"
	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/remotesync"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
	"nilswitt.dev/tmd-units/internal/usecase/settings"
	"nilswitt.dev/tmd-units/internal/usecase/tracking"
	"nilswitt.dev/tmd-units/internal/usecase/units"
)

// Server serves the HTTP API and the SPA.
type Server struct {
	cfg  *config.Config
	auth *accounts.Service
	// certificates also authenticate requests without a token.
	certificates auth.Certificates
	// apiTokens are tmd-kit's static API tokens of this server.
	apiTokens *apitoken.Service
	// accessTokens verifies the provider's tokens; it says whether the
	// provider's groups manage the administrator role.
	accessTokens *oidc.AccessTokens
	// logouts receives the provider's back-channel logouts.
	logouts LogoutReceiver
	// providerOrigins are the OpenID providers' origins, which the web UI
	// talks to (discovery, token and end-session endpoints).
	providerOrigins []string
	units           *units.Service
	audit           *audit.Service
	// settings are changed by administrators at runtime; the CSP follows them.
	settings *settings.Service
	// sync mirrors the units of other instances.
	sync *remotesync.Manager
	// tracking takes the reports of tracking apps (see osmand.go), which
	// osmand rate-limits.
	tracking *tracking.Service
	osmand   *osmandLimits
	// replica is Deps.Replica.
	replica http.Handler
	// shutdown is closed by CloseStreams to end long-lived connections;
	// streams tracks the ones still open.
	shutdown     chan struct{}
	shutdownOnce sync.Once
	streams      sync.WaitGroup
}

// Deps are the services a Server serves.
type Deps struct {
	Auth *accounts.Service
	// Certificates are the client certificates to accept; the zero value
	// accepts none.
	Certificates auth.Certificates
	APITokens    *apitoken.Service
	AccessTokens *oidc.AccessTokens
	Logouts      LogoutReceiver
	// ProviderOrigins are the origins of the OpenID providers, allowed in
	// the CSP's connect-src.
	ProviderOrigins []string
	Units           *units.Service
	Audit           *audit.Service
	Settings        *settings.Service
	// Sync may be nil.
	Sync     *remotesync.Manager
	Tracking *tracking.Service
	// Replica serves the change log to the read-only caches; nil without
	// an instance role.
	Replica http.Handler
}

// New returns a Server.
func New(cfg *config.Config, d Deps) *Server {
	return &Server{
		cfg: cfg, auth: d.Auth, certificates: d.Certificates, apiTokens: d.APITokens, accessTokens: d.AccessTokens, logouts: d.Logouts, providerOrigins: d.ProviderOrigins,
		units: d.Units, audit: d.Audit, settings: d.Settings, sync: d.Sync, tracking: d.Tracking, osmand: newOsmAndLimits(), replica: d.Replica,
		shutdown: make(chan struct{}),
	}
}

// CloseStreams ends every open event stream and waits until they are closed
// or ctx is done. http.Server.Shutdown does not track hijacked WebSocket
// connections, so call this after it.
func (s *Server) CloseStreams(ctx context.Context) error {
	s.shutdownOnce.Do(func() { close(s.shutdown) })

	done := make(chan struct{})

	go func() {
		s.streams.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// mapOrigin is the origin of the configured map style, if any.
func (s *Server) mapOrigin() string { return s.settings.Get().MapOrigin() }

// contentSecurityPolicy allows what the single-page app loads: its own
// scripts, the inline <style> tags MUI (Emotion) injects, the map's
// OpenStreetMap tiles and MapLibre's worker, which is served from assets/
// (see setWorkerUrl in frontend/src/pages/MapPage.tsx); blob: stays allowed
// for MapLibre's default blob workers. The WebSocket is same-origin, which
// 'self' covers.
// mapOrigin, unless empty, is where a configured map style (and the tiles,
// sprites and fonts it references) is loaded from. providerOrigins are the
// OpenID providers the UI signs in at: it fetches their discovery document
// and exchanges codes for tokens there.
func contentSecurityPolicy(mapOrigin string, providerOrigins []string) string {
	mapSources := "https://tile.openstreetmap.org"
	if mapOrigin != "" {
		mapSources += " " + mapOrigin
	}

	return "default-src 'self'; " +
		"script-src 'self'; " +
		"style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' data: blob: " + mapSources + "; " +
		"connect-src " + strings.Join(append([]string{"'self'", mapSources}, providerOrigins...), " ") + "; " +
		"worker-src 'self' blob:; " +
		"font-src 'self' data:; " +
		"frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
}

// securityHeaders sets hardening headers on every response; mapOrigin is
// read per request, as administrators can change the map style at runtime.
func securityHeaders(mapOrigin func() string, providerOrigins []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy(mapOrigin(), providerOrigins))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// decodeJSON decodes a JSON request body of at most 1 MiB into v, writing a
// 400 response and returning false if it is malformed.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}

	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("encode response", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// statusRecorder keeps the status for the request log. Hijack and Flush
// are for Gin's writer, which reaches the writer it wraps through
// http.Hijacker and http.Flusher instead of unwrapping it; Unwrap is for
// http.ResponseController.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Hijack hands the connection to the unit event WebSocket.
func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(r.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, fmt.Errorf("hijack: %w", err)
	}

	r.status = http.StatusSwitchingProtocols

	return conn, rw, nil
}

// Flush sends what was written so far. http.Flusher can't report an error,
// and a client that went away shows up at the next write anyway.
func (r *statusRecorder) Flush() {
	_ = http.NewResponseController(r.ResponseWriter).Flush()
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		level := slog.LevelInfo
		// Tracking apps report every few seconds.
		if isProbe(r.URL.Path) || r.URL.Path == osmandPath {
			level = slog.LevelDebug
		}

		slog.Log(r.Context(), level, "request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "remote", r.RemoteAddr, "duration", time.Since(start))
	})
}
