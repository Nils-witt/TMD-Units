package http

import "nilswitt.dev/tmd-kit/health"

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
