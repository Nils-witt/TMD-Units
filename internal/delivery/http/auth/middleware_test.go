package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"nilswitt.dev/tmd-kit/proxyauth"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
)

func TestRequireAdmin(t *testing.T) {
	t.Parallel()

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	tests := []struct {
		name     string
		user     *domain.User
		readOnly bool
		want     int
	}{
		{"no user", nil, false, http.StatusForbidden},
		{"regular user", &domain.User{Username: "u"}, false, http.StatusForbidden},
		{"admin", &domain.User{Username: "a", IsAdmin: true}, false, http.StatusOK},
		{"admin with a read-only token", &domain.User{Username: "a", IsAdmin: true}, true, http.StatusForbidden},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			if tc.user != nil {
				req = req.WithContext(context.WithValue(req.Context(), ctxKey{}, tc.user))
			}

			if tc.readOnly {
				req = req.WithContext(context.WithValue(req.Context(), readOnlyKey{}, true))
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
		{"bearer", map[string]string{authHeader: "Bearer abc.def.ghi"}, "abc.def.ghi"},
		{"lowercase scheme", map[string]string{authHeader: "bearer abc"}, "abc"},
		{"basic", map[string]string{authHeader: "Basic dXNlcjpwYXNz"}, ""},
		{"websocket", map[string]string{upgradeHeader: upgradeWebSocket, protocolHeader: "bearer, abc.def.ghi"}, "abc.def.ghi"},
		{"websocket other protocol", map[string]string{upgradeHeader: upgradeWebSocket, protocolHeader: "chat, abc"}, ""},
		{"protocol without upgrade", map[string]string{protocolHeader: "bearer, abc"}, ""},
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

// The headers of a token, and of a WebSocket handshake.
const (
	authHeader     = "Authorization"
	upgradeHeader  = "Upgrade"
	protocolHeader = "Sec-WebSocket-Protocol"

	upgradeWebSocket = "websocket"
)

// receiverToken is the notification receiver's token of fakeUsers.
const receiverToken = "receiver"

// fakeUsers authenticates the token "rw" as a full and "ro" as a read-only
// user, and receiverToken as a notification receiver.
type fakeUsers struct{}

func (fakeUsers) Authenticate(_ context.Context, token string) (accounts.Caller, error) {
	switch token {
	case "rw":
		return accounts.Caller{User: &domain.User{Username: "rw"}}, nil
	case "ro":
		return accounts.Caller{User: &domain.User{Username: "ro"}, ReadOnly: true}, nil
	case receiverToken:
		return accounts.Caller{User: &domain.User{Username: receiverToken, NotificationsOnly: true}}, nil
	default:
		return accounts.Caller{}, errors.New("invalid token")
	}
}

// UserForCertificate knows certUser only.
func (fakeUsers) UserForCertificate(_ context.Context, match proxyauth.Match, name string) (*domain.User, error) {
	switch {
	case name == failingName:
		return nil, errors.New("database down")
	case name == certUser && match == proxyauth.MatchUsername:
		return &domain.User{Username: certUser}, nil
	default:
		return nil, accounts.ErrUnknownCertificateUser
	}
}

func TestRequireAuth(t *testing.T) {
	t.Parallel()

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	tests := []struct {
		name   string
		method string
		token  string
		want   int
	}{
		{"no token", http.MethodGet, "", http.StatusUnauthorized},
		{"invalid token", http.MethodGet, "bad", http.StatusUnauthorized},
		{"full get", http.MethodGet, "rw", http.StatusOK},
		{"full post", http.MethodPost, "rw", http.StatusOK},
		{"read-only get", http.MethodGet, "ro", http.StatusOK},
		{"read-only head", http.MethodHead, "ro", http.StatusOK},
		{"read-only post", http.MethodPost, "ro", http.StatusForbidden},
		{"read-only delete", http.MethodDelete, "ro", http.StatusForbidden},
		{"notification receiver", http.MethodGet, receiverToken, http.StatusForbidden},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), tc.method, "/", nil)
			if tc.token != "" {
				req.Header.Set(authHeader, "Bearer "+tc.token)
			}

			rec := httptest.NewRecorder()
			RequireAuth(fakeUsers{}, Certificates{})(ok).ServeHTTP(rec, req)

			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestRequireNotificationAuth(t *testing.T) {
	t.Parallel()

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	for token, want := range map[string]int{
		receiverToken: http.StatusOK, "rw": http.StatusOK, "ro": http.StatusOK, "bad": http.StatusUnauthorized,
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		req.Header.Set(authHeader, "Bearer "+token)

		rec := httptest.NewRecorder()
		RequireNotificationAuth(fakeUsers{}, Certificates{})(ok).ServeHTTP(rec, req)

		if rec.Code != want {
			t.Errorf("%s: status = %d, want %d", token, rec.Code, want)
		}
	}
}
