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

func TestTokenFromRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{"none", nil, ""},
		{"bearer", map[string]string{"Authorization": "Bearer abc.def.ghi"}, "abc.def.ghi"},
		{"lowercase scheme", map[string]string{"Authorization": "bearer abc"}, "abc"},
		{"basic", map[string]string{"Authorization": "Basic dXNlcjpwYXNz"}, ""},
		{"websocket", map[string]string{"Upgrade": "websocket", "Sec-WebSocket-Protocol": "bearer, abc.def.ghi"}, "abc.def.ghi"},
		{"websocket other protocol", map[string]string{"Upgrade": "websocket", "Sec-WebSocket-Protocol": "chat, abc"}, ""},
		{"protocol without upgrade", map[string]string{"Sec-WebSocket-Protocol": "bearer, abc"}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}

			if got := TokenFromRequest(req); got != tc.want {
				t.Errorf("TokenFromRequest = %q, want %q", got, tc.want)
			}
		})
	}
}
