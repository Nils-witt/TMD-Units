package http

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"nilswitt.dev/tmd-kit/proxyauth"

	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
)

const certHeader = "X-Ssl-Client-Cn"

// TestClientCertificates checks the routes a certificate opens: all but the
// token routes, and the WebSockets only from this server's own origin.
func TestClientCertificates(t *testing.T) {
	t.Parallel()

	certificates, err := proxyauth.New(proxyauth.Config{
		Header: certHeader, TrustedProxies: proxyauth.Prefixes{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	_, srv, db := newDBServerWith(t, auth.Certificates{Authenticator: certificates, Match: proxyauth.MatchUsername})

	name := "cert-" + strings.ToLower(rand.Text()[:12])
	if _, err := db.Exec(t.Context(), `INSERT INTO users (username, is_admin, oidc_issuer, oidc_subject, created_at, updated_at)
		VALUES ($1, false, 'https://idp.example', $1, now(), now())`, name); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = db.Exec(context.WithoutCancel(t.Context()), `DELETE FROM users WHERE username = $1`, name)
	})

	for _, tc := range []struct {
		name, path, cn string
		want           int
	}{
		{"who am I", mePath, name, http.StatusOK},
		{"units", unitsPath, name, http.StatusOK},
		{"admin route", usersPath, name, http.StatusForbidden},
		{"tokens", tokensPath, name, http.StatusForbidden},
		{"unknown name", mePath, "nobody", http.StatusUnauthorized},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}

		req.Header.Set(certHeader, tc.cn)

		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}

		_ = res.Body.Close()

		if res.StatusCode != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, res.StatusCode, tc.want)
		}
	}

	for _, path := range []string{unitEventsPath, notificationEventsPath} {
		for origin, want := range map[string]int{
			srv.URL: http.StatusSwitchingProtocols, "": http.StatusSwitchingProtocols,
			"https://evil.example": http.StatusForbidden, "null": http.StatusForbidden,
		} {
			if got := dialWithCertificate(t, srv.URL+path, name, origin); got != want {
				t.Errorf("%s from %q: %d, want %d", path, origin, got, want)
			}
		}
	}
}

// dialWithCertificate returns the status of the WebSocket handshake.
func dialWithCertificate(t *testing.T, url, name, origin string) int {
	t.Helper()

	header := http.Header{certHeader: {name}}
	if origin != "" {
		header.Set("Origin", origin)
	}

	conn, res, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPHeader: header})
	if res == nil {
		t.Fatal(err)
	}

	if res.Body != nil { // nil after a successful handshake
		_ = res.Body.Close()
	}

	if conn != nil {
		_ = conn.CloseNow()
	}

	return res.StatusCode
}
