// Package server is the HTTP API, its auth and the embedded SPA.
package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"nilswitt.dev/tmd-kit/health"
	"nilswitt.dev/tmd-units/internal/audit"
	"nilswitt.dev/tmd-units/internal/auth"
	"nilswitt.dev/tmd-units/internal/config"
	"nilswitt.dev/tmd-units/internal/remotesync"
	"nilswitt.dev/tmd-units/internal/settings"
	"nilswitt.dev/tmd-units/internal/units"
)

// Server serves the HTTP API and the SPA.
type Server struct {
	cfg  *config.Config
	auth *auth.Service
	// oidc is nil when SSO is not configured.
	oidc  *auth.OIDCProvider
	units *units.Service
	audit *audit.Service
	// settings are changed by administrators at runtime; the CSP follows them.
	settings *settings.Service
	// sync mirrors the units of other instances.
	sync *remotesync.Manager
	// loginFailuresByIP and loginFailuresByUser throttle password guessing
	// (see handleLogin).
	loginFailuresByIP   *failureLimiter
	loginFailuresByUser *failureLimiter
	// shutdown is closed by CloseStreams to end long-lived connections;
	// streams tracks the ones still open.
	shutdown     chan struct{}
	shutdownOnce sync.Once
	streams      sync.WaitGroup
}

// New returns a Server. oidc and syncManager may be nil.
func New(cfg *config.Config, authService *auth.Service, oidc *auth.OIDCProvider, unitService *units.Service, auditService *audit.Service, settingsService *settings.Service, syncManager *remotesync.Manager) *Server {
	return &Server{
		cfg: cfg, auth: authService, oidc: oidc, units: unitService, audit: auditService, settings: settingsService, sync: syncManager,
		loginFailuresByIP:   newFailureLimiter(loginFailuresPerIP, loginFailureWindow),
		loginFailuresByUser: newFailureLimiter(loginFailuresPerUser, loginFailureWindow),
		shutdown:            make(chan struct{}),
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

// legacyHealthPath is the liveness probe from before tmd-kit's /health. It
// is deprecated and stays until the runtime interface changes (phase 9 of
// the TMD unification).
const legacyHealthPath = "/api/health"

// Handler builds the HTTP routes: the JSON API under /api, the probes (see
// Probes), which need no token, and the embedded single-page app for
// everything else.
func (s *Server) Handler(frontend fs.FS, probes http.Handler) http.Handler {
	mux := http.NewServeMux()
	authed := func(h http.HandlerFunc) http.Handler { return s.auth.RequireAuth(h) }
	admin := func(h http.HandlerFunc) http.Handler { return s.auth.RequireAuth(auth.RequireAdmin(h)) }

	mux.HandleFunc("GET /api/auth/methods", s.handleAuthMethods)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.Handle("GET /api/auth/me", authed(s.handleMe))

	if s.oidc != nil {
		mux.HandleFunc("GET "+oidcLoginPath, s.handleOIDCLogin)
		mux.HandleFunc("GET "+oidcCallbackPath, s.handleOIDCCallback)
	}

	mux.Handle("GET /api/users", admin(s.handleListUsers))
	mux.Handle("POST /api/users", admin(s.handleCreateUser))
	mux.Handle("PUT /api/users/{id}", admin(s.handleUpdateUser))
	mux.Handle("DELETE /api/users/{id}", admin(s.handleDeleteUser))
	mux.Handle("GET /api/users/{id}/tokens", admin(s.handleListTokens))
	mux.Handle("POST /api/users/{id}/tokens", admin(s.handleCreateToken))
	mux.Handle("DELETE /api/users/{id}/tokens/{tokenId}", admin(s.handleRevokeToken))
	mux.Handle("GET /api/users/{id}/api-keys", admin(s.handleListAPIKeys))
	mux.Handle("POST /api/users/{id}/api-keys", admin(s.handleCreateAPIKey))
	mux.Handle("DELETE /api/users/{id}/api-keys/{keyId}", admin(s.handleDeleteAPIKey))
	mux.Handle("GET /api/groups", admin(s.handleListGroups))
	mux.Handle("GET /api/audit-log", admin(s.handleListAuditLog))
	mux.Handle("GET /api/settings", authed(s.handleGetSettings))
	mux.Handle("PUT /api/settings", admin(s.handleUpdateSettings))
	mux.Handle("GET /api/sync/identity", admin(s.handleSyncIdentity))
	mux.Handle("GET /api/sync/remotes", admin(s.handleListSyncRemotes))
	mux.Handle("POST /api/sync/remotes", admin(s.handleCreateSyncRemote))
	mux.Handle("GET /api/sync/remotes/{id}", admin(s.handleGetSyncRemote))
	mux.Handle("PUT /api/sync/remotes/{id}", admin(s.handleUpdateSyncRemote))
	mux.Handle("DELETE /api/sync/remotes/{id}", admin(s.handleDeleteSyncRemote))
	mux.Handle("POST /api/sync/remotes/{id}/trigger", admin(s.handleTriggerSyncRemote))
	mux.Handle("GET /api/sync/remotes/{id}/logs", admin(s.handleSyncRemoteLogs))

	mux.Handle("GET /api/units", authed(s.handleListUnits))
	mux.Handle("GET /api/units/events", authed(s.handleUnitEvents))
	mux.Handle("POST /api/units", authed(s.handleCreateUnit))
	mux.Handle("GET /api/units/csv", authed(s.handleExportUnits))
	mux.Handle("POST /api/units/csv", authed(s.handleImportUnits))
	mux.Handle("GET /api/units/{id}", authed(s.handleGetUnit))
	mux.Handle("GET /api/units/{id}/positions", authed(s.handleUnitPositions))
	mux.Handle("GET /api/units/{id}/alarms", authed(s.handleListUnitAlarms))
	mux.Handle("POST /api/units/{id}/alarms", authed(s.handleCreateUnitAlarm))
	mux.Handle("PUT /api/units/{id}/position", authed(s.handleSetUnitPosition))
	mux.Handle("DELETE /api/units/{id}/position", authed(s.handleClearUnitPosition))
	mux.Handle("PUT /api/units/{id}/status", authed(s.handleSetUnitStatus))
	mux.Handle("DELETE /api/units/{id}/status", authed(s.handleClearUnitStatus))
	mux.Handle("POST /api/units/{id}/status-requests/{code}/acknowledge", authed(s.handleAcknowledgeStatusRequest))
	mux.Handle("PUT /api/units/{id}", authed(s.handleUpdateUnit))
	mux.Handle("PATCH /api/units/{id}", authed(s.handlePatchUnit))
	mux.Handle("DELETE /api/units/{id}", authed(s.handleDeleteUnit))

	mux.HandleFunc("GET /api/version", s.handleVersion)
	mux.HandleFunc("GET /api/instance", s.handleInstance)

	for _, path := range []string{health.LivePath, health.ReadyPath, health.StatusPath} {
		mux.Handle("GET "+path, probes)
	}

	mux.HandleFunc("GET "+legacyHealthPath, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})

	mux.Handle("/", spaHandler(frontend))

	return realIP(s.cfg.TrustedProxies, logRequests(securityHeaders(s.mapOrigin, s.cors(mux))))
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
// sprites and fonts it references) is loaded from.
func contentSecurityPolicy(mapOrigin string) string {
	mapSources := "https://tile.openstreetmap.org"
	if mapOrigin != "" {
		mapSources += " " + mapOrigin
	}

	return "default-src 'self'; " +
		"script-src 'self'; " +
		"style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' data: blob: " + mapSources + "; " +
		"connect-src 'self' " + mapSources + "; " +
		"worker-src 'self' blob:; " +
		"font-src 'self' data:; " +
		"frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
}

// securityHeaders sets hardening headers on every response; mapOrigin is
// read per request, as administrators can change the map style at runtime.
func securityHeaders(mapOrigin func() string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy(mapOrigin()))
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

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap lets http.ResponseController reach the underlying writer, which the
// WebSocket upgrade needs to hijack the connection.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		level := slog.LevelInfo
		if isProbe(r.URL.Path) {
			level = slog.LevelDebug
		}

		slog.Log(r.Context(), level, "request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "remote", r.RemoteAddr, "duration", time.Since(start))
	})
}
