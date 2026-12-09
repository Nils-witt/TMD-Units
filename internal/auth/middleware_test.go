package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"nilswitt.dev/tmd-units/internal/domain"
)

func TestRequireAdmin(t *testing.T) {
	t.Parallel()

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	tests := []struct {
		name string
		user *domain.User
		want int
	}{
		{"no user", nil, http.StatusForbidden},
		{"regular user", &domain.User{Username: "u"}, http.StatusForbidden},
		{"admin", &domain.User{Username: "a", IsAdmin: true}, http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			if tc.user != nil {
				req = req.WithContext(context.WithValue(req.Context(), ctxKey{}, tc.user))
			}

			rec := httptest.NewRecorder()
			RequireAdmin(ok).ServeHTTP(rec, req)

			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}
