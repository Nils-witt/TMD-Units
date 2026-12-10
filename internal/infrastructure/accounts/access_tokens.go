package accounts

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// SetOIDCAccessTokens makes Authenticate also accept access tokens verified
// by a, unless r says a back-channel logout revoked them. Either may be nil.
func (s *Service) SetOIDCAccessTokens(a *oidc.AccessTokens, r Revocations) {
	s.accessTokens, s.revoked = a, r
}

func (s *Service) isRevoked(id oidc.Identity) bool {
	return s.revoked != nil && s.revoked.Revoked(id.Subject, id.SID, id.IssuedAt)
}

// userForAccessToken reports whether raw is a token from one of the trusted
// OIDC issuers (handled) and, if so, the account it authenticates as,
// provisioning one on first use, and whether it may only read. A token from
// any other issuer — this app's own tokens, or anything that isn't a JWT at
// all — is left unhandled for the other paths. err is non-nil only for a
// handled token that failed verification, was revoked, or whose account
// could not be resolved.
func (s *Service) userForAccessToken(ctx context.Context, raw string) (user *domain.User, readOnly, handled bool, err error) {
	a := s.accessTokens
	if !a.Handles(raw) {
		return nil, false, false, nil
	}

	key := sha256.Sum256([]byte(raw))
	if e, ok := a.Cached(key); ok {
		// Checked on every request, so a logout applies to cached tokens
		// right away.
		if s.isRevoked(e.Identity) {
			return nil, false, true, ErrSignedOut
		}
		// Loaded every time, so a deleted account or changed role applies
		// right away rather than when the cache entry expires.
		cached, err := postgres.One[domain.User](ctx, s.db, `SELECT `+userColumns+` FROM users WHERE id = $1`, e.UserID)
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, false, true, ErrInvalidSession
		}

		if err != nil {
			return nil, false, true, err
		}

		return &cached, e.Identity.ReadOnly, true, nil
	}

	id, expiry, hasGroups, err := a.Verify(ctx, raw)
	if err != nil {
		slog.Debug("oidc access token rejected", "err", err)
		return nil, false, true, ErrInvalidSession
	}

	if s.isRevoked(id) {
		return nil, false, true, ErrSignedOut
	}

	user, err = s.userForOIDCIdentity(ctx, id)
	if err != nil {
		return nil, false, true, err
	}
	// Many providers only put groups into the ID token; an access token
	// without the claim leaves the account's groups alone instead of
	// wiping them.
	if hasGroups {
		if err := s.syncOIDCGroups(ctx, user, id); err != nil {
			return nil, false, true, err
		}
	}

	a.Remember(key, user.ID, id, expiry)

	return user, id.ReadOnly, true, nil
}
