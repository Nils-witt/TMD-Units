package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"nilswitt.dev/tmd-kit/buildinfo"
)

func TestHandleVersion(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	(&Server{}).handleVersion(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/version", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var got buildinfo.Info
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if want := buildinfo.Get(); got != want {
		t.Fatalf("body = %+v, want %+v", got, want)
	}
}
