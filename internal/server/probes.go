package server

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"nilswitt.dev/tmd-kit/health"
)

// Probes serves tmd-kit's /health, /ready and /api/status. The kit's
// handlers are gin handlers while this server still routes with the
// standard library ServeMux, so they run on an engine of their own that
// Handler mounts at those paths.
func Probes(ready *health.Readiness, status *health.Status) http.Handler {
	gin.SetMode(gin.ReleaseMode)

	engine := gin.New()
	health.Register(engine, ready, status)

	return engine
}

// isProbe reports whether path is polled by health checks every few
// seconds, which would drown out every other line of the request log.
func isProbe(path string) bool {
	switch path {
	case health.LivePath, health.ReadyPath, legacyHealthPath:
		return true
	default:
		return false
	}
}
