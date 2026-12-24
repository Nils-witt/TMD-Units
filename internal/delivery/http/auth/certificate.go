package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"nilswitt.dev/tmd-kit/proxyauth"

	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
)

// Certificates are the client certificates a reverse proxy verified. The zero
// value accepts none.
type Certificates struct {
	// Authenticator decides whether a request is such a client's, by the same
	// rules in every TMD service.
	Authenticator proxyauth.Authenticator
	// Match is what the common name is compared with.
	Match proxyauth.Match
}

type (
	peerKey        struct{}
	certificateKey struct{}
	recheckKey     struct{}
)

// recheck checks again who a request authenticated as.
type recheck func(ctx context.Context) error

// ErrNoSession is Recheck's for a request that did not pass a Require
// middleware.
var ErrNoSession = errors.New("not authenticated")

// KeepPeer remembers the address the connection comes from. It must wrap
// whatever replaces RemoteAddr with the client's address: only the direct peer
// says whether a certificate's name can be trusted.
func KeepPeer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), peerKey{}, r.RemoteAddr)))
	})
}

// fromPeer returns r with the RemoteAddr that KeepPeer saw.
func fromPeer(r *http.Request) *http.Request {
	peer, ok := r.Context().Value(peerKey{}).(string)
	if !ok {
		return r
	}

	clone := *r
	clone.RemoteAddr = peer

	return &clone
}

// ByCertificate reports whether the request authenticated with a client
// certificate, which a browser sends along for any site, rather than with a
// token.
func ByCertificate(ctx context.Context) bool {
	byCertificate, _ := ctx.Value(certificateKey{}).(bool)
	return byCertificate
}

// Recheck returns an error once the token or client certificate that the
// request of ctx authenticated with is no longer accepted, for the connections
// that outlive it.
func Recheck(ctx context.Context) error {
	check, ok := ctx.Value(recheckKey{}).(recheck)
	if !ok {
		return ErrNoSession
	}

	return check(ctx)
}

// serveCertificate serves a request without a token, if a client certificate
// authenticates it.
func (g guard) serveCertificate(w http.ResponseWriter, r *http.Request, next http.Handler) {
	commonName := g.certificates.Authenticator.CommonName
	if g.isWebSocket {
		commonName = g.certificates.Authenticator.CommonNameForWebSocket
	}

	name, ok := commonName(fromPeer(r))
	if !ok {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeAuthError(w, http.StatusUnauthorized, "unauthorized")

		return
	}

	ctx := r.Context()

	user, err := g.users.UserForCertificate(ctx, g.certificates.Match, name)
	if errors.Is(err, accounts.ErrUnknownCertificateUser) {
		slog.WarnContext(ctx, "rejected a client certificate that names no account")
		// The web UI tells this apart from no certificate.
		writeAuthError(w, http.StatusUnauthorized, err.Error())

		return
	}

	if err != nil {
		slog.ErrorContext(ctx, "failed to look up the account of a client certificate", "err", err)
		writeAuthError(w, http.StatusInternalServerError, "failed to check client certificate")

		return
	}

	ctx = context.WithValue(ctx, ctxKey{}, user)
	ctx = context.WithValue(ctx, certificateKey{}, true)
	ctx = context.WithValue(ctx, recheckKey{}, recheck(func(ctx context.Context) error {
		_, err := g.users.UserForCertificate(ctx, g.certificates.Match, name)
		return err
	}))

	next.ServeHTTP(w, r.WithContext(ctx))
}
