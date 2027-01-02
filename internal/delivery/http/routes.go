package http

import (
	"io/fs"
	"net/http"
	"net/netip"

	"github.com/gin-gonic/gin"

	kitauth "nilswitt.dev/tmd-kit/auth"
	"nilswitt.dev/tmd-kit/health"
	"nilswitt.dev/tmd-kit/instance"
	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
)

// Handler builds the HTTP routes on one Gin engine: the JSON API under /api,
// tmd-kit's probes (/health, /ready, /api/status), which need no token, and
// the embedded single-page app for everything else. It panics if a route
// conflicts with another; TestRoutes catches that before it ships.
func (s *Server) Handler(frontend fs.FS, ready *health.Readiness, status *health.Status) http.Handler {
	engine := newEngine()

	// realIP replaces the address, but leaves the headers ClientAddr reads.
	limiter := kitauth.NewFailureLimiter(s.cfg.AuthFailures, func(r *http.Request) (netip.Addr, bool) {
		return s.cfg.ProxyAuth.TrustedProxies.ClientAddr(auth.FromPeer(r))
	})

	public := routeGroup{engine}
	requireAuth := limiter.Wrap(fromMiddleware(auth.RequireAuth(s.auth, s.certificates)))
	authed := routeGroup{engine.Group("", requireAuth)}
	admin := routeGroup{engine.Group("", requireAuth, fromMiddleware(auth.RequireAdmin))}

	s.registerAuthRoutes(public, authed)
	s.registerTokenRoutes(engine.Group("", requireAuth, s.recordTokenChanges))
	s.registerAdminRoutes(admin)
	routeGroup{engine.Group("", limiter.Wrap(fromMiddleware(auth.RequireNotificationAuth(s.auth, s.certificates))))}.
		get(notificationEventsPath, s.handleNotificationEvents)
	routeGroup{engine.Group("", limiter.Wrap(fromMiddleware(auth.RequireWebSocketAuth(s.auth, s.certificates))))}.
		get(unitEventsPath, s.handleUnitEvents)
	s.registerUnitRoutes(authed)

	authed.get("/api/settings", s.handleGetSettings)
	public.get("/api/version", s.handleVersion)
	public.get("/api/instance", s.handleInstance)
	public.get(uiConfigPath, s.handleUIConfig)

	// A report is a write, also with GET, so a read-only cache takes none.
	if !s.cfg.Instance.ReadOnly() {
		// Not get: a HEAD must not store a report.
		public.GET(osmandPath, gin.WrapF(s.handleOsmAnd))
		public.post(osmandPath, s.handleOsmAnd)
	}

	health.Register(engine, ready, status)
	engine.NoRoute(apiNotFoundOrSPA(spaHandler(frontend)))

	if s.replica != nil {
		// It checks the signature of the requests itself.
		engine.GET(instance.Path+"/*path", gin.WrapH(s.replica))
	}

	var routes http.Handler = engine
	if s.cfg.Instance.ReadOnly() {
		routes = instance.RefuseWrites(engine, nil)
	}

	handler := logRequests(securityHeaders(s.mapOrigin, s.providerOrigins, s.cors(routes)))

	return auth.KeepPeer(realIP(s.cfg.ProxyAuth.TrustedProxies, handler))
}

func (s *Server) registerAuthRoutes(public, authed routeGroup) {
	public.post(backchannelLogoutPath, s.handleBackchannelLogout)
	authed.get("/api/auth/me", s.handleMe)
}

func (s *Server) registerAdminRoutes(admin routeGroup) {
	admin.get("/api/users", s.handleListUsers)
	admin.put("/api/users/:id", s.handleUpdateUser)
	admin.delete("/api/users/:id", s.handleDeleteUser)
	admin.get("/api/users/:id/api-keys", s.handleListAPIKeys)
	admin.post("/api/users/:id/api-keys", s.handleCreateAPIKey)
	admin.delete("/api/users/:id/api-keys/:keyId", s.handleDeleteAPIKey)
	admin.post("/api/notification-receivers", s.handleCreateNotificationReceiver)
	admin.get("/api/groups", s.handleListGroups)
	admin.get("/api/audit-log", s.handleListAuditLog)
	admin.put("/api/settings", s.handleUpdateSettings)
	s.registerSyncRoutes(admin)
}

func (s *Server) registerSyncRoutes(admin routeGroup) {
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
	authed.post("/api/units", s.handleCreateUnit)
	authed.get("/api/units/csv", s.handleExportUnits)
	authed.get("/api/units/positions", s.handleUnitPositionsAt)
	authed.post("/api/units/csv", s.handleImportUnits)
	authed.get("/api/units/:id", s.handleGetUnit)
	authed.get("/api/units/:id/positions", s.handleUnitPositions)
	authed.get("/api/units/:id/notifications", s.handleListUnitNotifications)
	authed.post("/api/units/:id/notifications", s.handleCreateUnitNotification)
	// Deprecated: the routes from before there were other kinds than alarms.
	authed.get("/api/units/:id/alarms", s.handleListUnitAlarms)
	authed.post("/api/units/:id/alarms", s.handleCreateUnitAlarm)
	authed.put("/api/units/:id/position", s.handleSetUnitPosition)
	authed.delete("/api/units/:id/position", s.handleClearUnitPosition)
	authed.get("/api/units/:id/tracking-keys", s.handleListTrackingKeys)
	authed.post("/api/units/:id/tracking-keys", s.handleCreateTrackingKey)
	authed.delete("/api/units/:id/tracking-keys/:keyId", s.handleDeleteTrackingKey)
	authed.put("/api/units/:id/status", s.handleSetUnitStatus)
	authed.delete("/api/units/:id/status", s.handleClearUnitStatus)
	authed.post("/api/units/:id/status-requests/:code/acknowledge", s.handleAcknowledgeStatusRequest)
	authed.put("/api/units/:id", s.handleUpdateUnit)
	authed.patch("/api/units/:id", s.handlePatchUnit)
	authed.delete("/api/units/:id", s.handleDeleteUnit)
}
