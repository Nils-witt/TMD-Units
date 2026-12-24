// Package auth authenticates the API's requests: it reads the bearer token,
// resolves it to the account it was issued for, and keeps that account in
// the request context.
package auth

import (
	"context"
	"net/http"
	"strings"

	kitauth "nilswitt.dev/tmd-kit/auth"
	"nilswitt.dev/tmd-kit/proxyauth"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
)

// WebSocketProtocol is the WebSocket subprotocol that marks the next one as
// an access token. Browsers can't set headers on a WebSocket handshake, so
// clients offer the subprotocols "bearer, <token>" instead of an
// Authorization header, and the server selects "bearer".
const WebSocketProtocol = "bearer"

type ctxKey struct{}

// readOnlyKey marks a request authenticated with a read-only token.
type readOnlyKey struct{}

// UserFromContext returns the authenticated user set by RequireAuth.
func UserFromContext(ctx context.Context) *domain.User {
	user, _ := ctx.Value(ctxKey{}).(*domain.User)
	return user
}

func readOnlyFromContext(ctx context.Context) bool {
	readOnly, _ := ctx.Value(readOnlyKey{}).(bool)
	return readOnly
}

// TokenFromRequest returns the access token of an "Authorization: Bearer"
// header or, on a WebSocket handshake, of the subprotocols (see
// WebSocketProtocol). It returns "" if there is none.
func TokenFromRequest(r *http.Request) string {
	if scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " "); ok && strings.EqualFold(scheme, "Bearer") {
		return strings.TrimSpace(token)
	}

	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		var protocols []string

		for _, v := range r.Header.Values("Sec-WebSocket-Protocol") {
			for p := range strings.SplitSeq(v, ",") {
				protocols = append(protocols, strings.TrimSpace(p))
			}
		}

		if len(protocols) == 2 && protocols[0] == WebSocketProtocol {
			return protocols[1]
		}
	}

	return ""
}

// Users resolves access tokens to the accounts they authenticate as.
type Users interface {
	// Authenticate returns who token authenticates as, or an error if it
	// doesn't authenticate anyone.
	Authenticate(ctx context.Context, token string) (accounts.Caller, error)
	// UserForCertificate returns the account a client certificate names, or
	// accounts.ErrUnknownCertificateUser.
	UserForCertificate(ctx context.Context, match proxyauth.Match, name string) (*domain.User, error)
}

// RequireAuth returns a middleware that rejects requests without an access
// token users accept, and stores the authenticated user in the request
// context, with tmd-kit's principal for the token routes (tokenhttp). A
// read-only token (one from an OIDC_READONLY_ISSUERS issuer) may
// only GET and HEAD; anything else is refused with 403, and so is any
// request RequireAdmin guards. A notification receiver (domain.User.NotificationsOnly) is
// refused with 403 too; only RequireNotificationAuth lets it in.
//
// Without a token, a client certificate certificates accepts acts as the
// account it names, with all its rights, but has no tmd-kit principal, so the
// token routes refuse it. It opens no WebSocket; see RequireWebSocketAuth.
func RequireAuth(users Users, certificates Certificates) func(http.Handler) http.Handler {
	return guard{users: users, certificates: certificates}.middleware
}

// RequireWebSocketAuth is RequireAuth for a WebSocket endpoint, which must
// check the Origin header itself if ByCertificate reports true.
func RequireWebSocketAuth(users Users, certificates Certificates) func(http.Handler) http.Handler {
	return guard{users: users, certificates: certificates, isWebSocket: true}.middleware
}

// RequireNotificationAuth is RequireWebSocketAuth for the stream that
// notification receivers may use as well.
func RequireNotificationAuth(users Users, certificates Certificates) func(http.Handler) http.Handler {
	return guard{users: users, certificates: certificates, isWebSocket: true, allowReceivers: true}.middleware
}

// guard is what the Require middlewares differ in.
type guard struct {
	users          Users
	certificates   Certificates
	isWebSocket    bool
	allowReceivers bool
}

func (g guard) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := TokenFromRequest(r)
		if token == "" {
			g.serveCertificate(w, r, next)
			return
		}

		caller, err := g.users.Authenticate(r.Context(), token)
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			writeAuthError(w, http.StatusUnauthorized, "unauthorized")

			return
		}

		if caller.ReadOnly && r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeAuthError(w, http.StatusForbidden, "read-only token")
			return
		}

		if caller.User.NotificationsOnly && !g.allowReceivers {
			writeAuthError(w, http.StatusForbidden, "this account may only receive notifications")
			return
		}

		ctx := context.WithValue(r.Context(), ctxKey{}, caller.User)
		ctx = context.WithValue(ctx, recheckKey{}, recheck(func(ctx context.Context) error {
			_, err := g.users.Authenticate(ctx, token)
			return err
		}))

		if caller.ReadOnly {
			ctx = context.WithValue(ctx, readOnlyKey{}, true)
		}

		if caller.Principal != nil {
			ctx = kitauth.WithPrincipal(ctx, *caller.Principal)
		}

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireAdmin rejects authenticated users without the administrator role,
// and read-only tokens: another application's token must not administer
// this server, even an administrator's. It must be wrapped by RequireAuth.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user := UserFromContext(r.Context()); user == nil || !user.IsAdmin || readOnlyFromContext(r.Context()) {
			writeAuthError(w, http.StatusForbidden, "forbidden")
			return
		}

		next.ServeHTTP(w, r)
	})
}

func writeAuthError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
}
