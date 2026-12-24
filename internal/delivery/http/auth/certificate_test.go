package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	kitauth "nilswitt.dev/tmd-kit/auth"
	"nilswitt.dev/tmd-kit/proxyauth"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
)

const (
	cnHeader    = "X-SSL-Client-CN"
	certUser    = "alice"
	failingName = "failing"
	trustedPeer = "10.1.2.3:4567"
	otherPeer   = "192.0.2.1:4567"
)

func testCertificates(t *testing.T) Certificates {
	t.Helper()

	a, err := proxyauth.New(proxyauth.Config{
		Header: cnHeader, TrustedProxies: proxyauth.Prefixes{netip.MustParsePrefix("10.0.0.0/8")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	return Certificates{Authenticator: a, Match: proxyauth.MatchUsername}
}

func TestCertificates(t *testing.T) {
	t.Parallel()

	certificates := testCertificates(t)
	upgrade := map[string]string{upgradeHeader: upgradeWebSocket}

	tests := []struct {
		name, method, peer, cn string
		headers                map[string]string
		socket                 bool
		want                   int
		wantBody               string
	}{
		{"reads", http.MethodGet, trustedPeer, certUser, nil, false, http.StatusOK, certUser},
		{"writes", http.MethodPost, trustedPeer, certUser, nil, false, http.StatusOK, certUser},
		{"writes for another site", http.MethodPost, trustedPeer, certUser, map[string]string{"Origin": "https://evil.example"}, false, http.StatusUnauthorized, `"unauthorized"`},
		{"unknown name", http.MethodGet, trustedPeer, "mallory", nil, false, http.StatusUnauthorized, `"unknown client certificate user"`},
		{"lookup fails", http.MethodGet, trustedPeer, failingName, nil, false, http.StatusInternalServerError, "failed to check"},
		{"untrusted peer", http.MethodGet, otherPeer, certUser, nil, false, http.StatusUnauthorized, `"unauthorized"`},
		{"token wins", http.MethodGet, trustedPeer, certUser, map[string]string{authHeader: "Bearer rw"}, false, http.StatusOK, "rw"},
		{"rejected token doesn't fall back", http.MethodGet, trustedPeer, certUser, map[string]string{authHeader: "Bearer bad"}, false, http.StatusUnauthorized, ""},
		{"no WebSocket on other routes", http.MethodGet, trustedPeer, certUser, upgrade, false, http.StatusUnauthorized, ""},
		{"WebSocket", http.MethodGet, trustedPeer, certUser, upgrade, true, http.StatusOK, certUser},
		{
			"rejected WebSocket token doesn't fall back", http.MethodGet, trustedPeer, certUser,
			map[string]string{upgradeHeader: upgradeWebSocket, protocolHeader: "bearer, bad"},
			true, http.StatusUnauthorized, "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			require := RequireAuth
			if tc.socket {
				require = RequireWebSocketAuth
			}

			guarded := require(fakeUsers{}, certificates)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, hasPrincipal := kitauth.FromContext(r.Context())
				if ByCertificate(r.Context()) != (tc.wantBody == certUser) || hasPrincipal {
					t.Error("taken for the wrong kind of session")
				}

				_, _ = w.Write([]byte(UserFromContext(r.Context()).Username))
			}))
			// As behind a proxy: the client's address replaces the peer's.
			handler := KeepPeer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.RemoteAddr = "10.9.9.9"
				guarded.ServeHTTP(w, r)
			}))

			req := httptest.NewRequestWithContext(t.Context(), tc.method, "/", nil)
			req.RemoteAddr = tc.peer
			req.Header.Set(cnHeader, tc.cn)

			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.want || !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Errorf("got %d %s, want %d %s", rec.Code, rec.Body, tc.want, tc.wantBody)
			}
		})
	}
}

// revocableUsers finds the certificate's account until isRevoked.
type revocableUsers struct {
	fakeUsers

	isRevoked *bool
}

func (u revocableUsers) UserForCertificate(ctx context.Context, match proxyauth.Match, name string) (*domain.User, error) {
	if *u.isRevoked {
		return nil, accounts.ErrUnknownCertificateUser
	}

	return u.fakeUsers.UserForCertificate(ctx, match, name)
}

func TestRecheck(t *testing.T) {
	t.Parallel()

	if err := Recheck(t.Context()); !errors.Is(err, ErrNoSession) {
		t.Errorf("without a session: %v", err)
	}

	isRevoked := false
	handler := RequireAuth(revocableUsers{isRevoked: &isRevoked}, testCertificates(t))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if err := Recheck(r.Context()); err != nil {
			t.Errorf("a valid certificate: %v", err)
		}

		isRevoked = true

		if err := Recheck(r.Context()); !errors.Is(err, accounts.ErrUnknownCertificateUser) {
			t.Errorf("a user disabled meanwhile: %v", err)
		}
	}))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.RemoteAddr = trustedPeer
	req.Header.Set(cnHeader, certUser)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if !isRevoked {
		t.Error("the certificate was refused")
	}
}
