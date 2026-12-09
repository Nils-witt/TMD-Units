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

// SetOIDCAccessTokens makes UserForToken also accept access tokens verified
// by a, which may be nil to accept only this app's own tokens.
func (s *Service) SetOIDCAccessTokens(a *oidc.AccessTokens) { s.accessTokens = a }

// userForAccessToken reports whether raw is a token from one of the trusted
// OIDC issuers (handled) and, if so, the account it authenticates as,
// provisioning one on first use. A token from any other issuer — this app's
// own tokens, or anything that isn't a JWT at all — is left unhandled for
// the session lookup. err is non-nil only for a handled token that failed
// verification or account resolution.
func (s *Service) userForAccessToken(ctx context.Context, raw string) (user *domain.User, handled bool, err error) {
	a := s.accessTokens
	if !a.Handles(raw) {
		return nil, false, nil
	}

	key := sha256.Sum256([]byte(raw))
	if userID, ok := a.Cached(key); ok {
		// Loaded every time, so a deleted account or changed role applies
		// right away rather than when the cache entry expires.
		cached, err := postgres.One[domain.User](ctx, s.db, `SELECT `+userColumns+` FROM users WHERE id = $1`, userID)
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, true, ErrInvalidSession
		}

		if err != nil {
			return nil, true, err
		}

		return &cached, true, nil
	}

	id, expiry, hasGroups, err := a.Verify(ctx, raw)
	if err != nil {
		slog.Debug("oidc access token rejected", "err", err)
		return nil, true, ErrInvalidSession
	}

	user, err = s.userForOIDCIdentity(ctx, id)
	if err != nil {
		return nil, true, err
	}
	// Many providers only put groups into the ID token; an access token
	// without the claim leaves the account's groups alone instead of
	// wiping them.
	if hasGroups {
		if err := s.syncOIDCGroups(ctx, user, id); err != nil {
			return nil, true, err
		}
	}

	a.Remember(key, user.ID, expiry)

	return user, true, nil
}
