package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/health"
)

func TestProbes(t *testing.T) {
	t.Parallel()

	var dbDown bool

	ready := health.NewReadiness("i1", health.Check{Name: "database", Check: func(context.Context) error {
		if dbDown {
			return errors.New("down")
		}

		return nil
	}})
	h := newEngine()
	registerProbes(h, ready, health.NewStatus(buildinfo.Get(), "i1"))

	get := func(path string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

		return rec.Code
	}

	for _, path := range []string{health.LivePath, health.ReadyPath, health.StatusPath, legacyHealthPath} {
		if code := get(path); code != http.StatusOK {
			t.Errorf("%s = %d, want 200", path, code)
		}
	}

	dbDown = true

	if code := get(health.ReadyPath); code != http.StatusServiceUnavailable {
		t.Errorf("ready with the database down = %d, want 503", code)
	}

	// Liveness checks no dependency, so an outage never restarts the server.
	if code := get(health.LivePath); code != http.StatusOK {
		t.Errorf("live with the database down = %d, want 200", code)
	}

	dbDown = false

	ready.Drain()

	if code := get(health.ReadyPath); code != http.StatusServiceUnavailable {
		t.Errorf("ready while draining = %d, want 503", code)
	}
}

func TestIsProbe(t *testing.T) {
	t.Parallel()

	for path, want := range map[string]bool{"/health": true, "/ready": true, "/api/health": true, "/api/status": false, "/api/units": false} {
		if got := isProbe(path); got != want {
			t.Errorf("isProbe(%q) = %t, want %t", path, got, want)
		}
	}
}
