package http

import (
	"io/fs"
	"net/http"

	"github.com/gin-gonic/gin"

	"nilswitt.dev/tmd-kit/health"
	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
)

// legacyHealthPath is the liveness probe from before tmd-kit's /health. It
// is deprecated and stays until the runtime interface changes (phase 9 of
// the TMD unification).
const legacyHealthPath = "/api/health"

// Handler builds the HTTP routes on one Gin engine: the JSON API under /api,
// tmd-kit's probes (/health, /ready, /api/status), which need no token, and
// the embedded single-page app for everything else. It panics if a route
// conflicts with another; TestRoutes catches that before it ships.
func (s *Server) Handler(frontend fs.FS, ready *health.Readiness, status *health.Status) http.Handler {
	engine := newEngine()

	public := routeGroup{engine}
	authed := routeGroup{engine.Group("", fromMiddleware(auth.RequireAuth(s.auth)))}
	admin := routeGroup{engine.Group("", fromMiddleware(auth.RequireAuth(s.auth)), fromMiddleware(auth.RequireAdmin))}

	s.registerAuthRoutes(public, authed)
	s.registerAdminRoutes(admin)
	s.registerUnitRoutes(authed)

	authed.get("/api/settings", s.handleGetSettings)
	public.get("/api/version", s.handleVersion)
	public.get("/api/instance", s.handleInstance)

	registerProbes(engine, ready, status)
	engine.NoRoute(apiNotFoundOrSPA(spaHandler(frontend)))

	return realIP(s.cfg.TrustedProxies, logRequests(securityHeaders(s.mapOrigin, s.cors(engine))))
}

// registerProbes serves tmd-kit's /health, /ready and /api/status, and the
// deprecated /api/health.
func registerProbes(engine *gin.Engine, ready *health.Readiness, status *health.Status) {
	health.Register(engine, ready, status)

	routeGroup{engine}.get(legacyHealthPath, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}

func (s *Server) registerAuthRoutes(public, authed routeGroup) {
	public.get("/api/auth/methods", s.handleAuthMethods)
	public.post("/api/auth/login", s.handleLogin)
	public.post("/api/auth/logout", s.handleLogout)
	authed.get("/api/auth/me", s.handleMe)

	if s.oidc != nil {
		public.get(oidcLoginPath, s.handleOIDCLogin)
		public.get(oidcCallbackPath, s.handleOIDCCallback)
	}
}

func (s *Server) registerAdminRoutes(admin routeGroup) {
	admin.get("/api/users", s.handleListUsers)
	admin.post("/api/users", s.handleCreateUser)
	admin.put("/api/users/:id", s.handleUpdateUser)
	admin.delete("/api/users/:id", s.handleDeleteUser)
	admin.get("/api/users/:id/tokens", s.handleListTokens)
	admin.post("/api/users/:id/tokens", s.handleCreateToken)
	admin.delete("/api/users/:id/tokens/:tokenId", s.handleRevokeToken)
	admin.get("/api/users/:id/api-keys", s.handleListAPIKeys)
	admin.post("/api/users/:id/api-keys", s.handleCreateAPIKey)
	admin.delete("/api/users/:id/api-keys/:keyId", s.handleDeleteAPIKey)
	admin.get("/api/groups", s.handleListGroups)
	admin.get("/api/audit-log", s.handleListAuditLog)
	admin.put("/api/settings", s.handleUpdateSettings)
	admin.get("/api/sync/identity", s.handleSyncIdentity)
	admin.get("/api/sync/remotes", s.handleListSyncRemotes)
	admin.post("/api/sync/remotes", s.handleCreateSyncRemote)
	admin.get("/api/sync/remotes/:id", s.handleGetSyncRemote)
	admin.put("/api/sync/remotes/:id", s.handleUpdateSyncRemote)
	admin.delete("/api/sync/remotes/:id", s.handleDeleteSyncRemote)
	admin.post("/api/sync/remotes/:id/trigger", s.handleTriggerSyncRemote)
	admin.get("/api/sync/remotes/:id/logs", s.handleSyncRemoteLogs)
}

func (s *Server) registerUnitRoutes(authed routeGroup) {
	authed.get("/api/units", s.handleListUnits)
	authed.get("/api/units/events", s.handleUnitEvents)
	authed.post("/api/units", s.handleCreateUnit)
	authed.get("/api/units/csv", s.handleExportUnits)
	authed.post("/api/units/csv", s.handleImportUnits)
	authed.get("/api/units/:id", s.handleGetUnit)
	authed.get("/api/units/:id/positions", s.handleUnitPositions)
	authed.get("/api/units/:id/alarms", s.handleListUnitAlarms)
	authed.post("/api/units/:id/alarms", s.handleCreateUnitAlarm)
	authed.put("/api/units/:id/position", s.handleSetUnitPosition)
	authed.delete("/api/units/:id/position", s.handleClearUnitPosition)
	authed.put("/api/units/:id/status", s.handleSetUnitStatus)
	authed.delete("/api/units/:id/status", s.handleClearUnitStatus)
	authed.post("/api/units/:id/status-requests/:code/acknowledge", s.handleAcknowledgeStatusRequest)
	authed.put("/api/units/:id", s.handleUpdateUnit)
	authed.patch("/api/units/:id", s.handlePatchUnit)
	authed.delete("/api/units/:id", s.handleDeleteUnit)
}
