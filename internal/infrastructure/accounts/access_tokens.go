package accounts

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"

	kitauth "nilswitt.dev/tmd-kit/auth"
	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-kit/tokens"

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

// callerForAccessToken is userForAccessToken as a Caller, with the tmd-kit
// principal tokenhttp authorizes by: its groups decide who manages the
// service accounts' tokens (ADMIN_GROUP).
func (s *Service) callerForAccessToken(ctx context.Context, raw string) (Caller, bool, error) {
	user, id, handled, err := s.userForAccessToken(ctx, raw)
	if !handled || err != nil {
		return Caller{}, handled, err
	}

	op := oidcauth.Principal{
		Issuer: id.Issuer, Subject: id.Subject, Username: id.PreferredUsername, Email: id.Email, Groups: id.Groups,
		IssuedAt: id.IssuedAt, ExpiresAt: id.ExpiresAt, AuthTime: id.AuthTime, SID: id.SID, ReadOnly: id.ReadOnly,
	}

	return Caller{
		User: user, ReadOnly: id.ReadOnly,
		Principal: &kitauth.Principal{
			Method: kitauth.MethodOIDC, Subject: id.Subject, OwnerKind: tokens.OwnerUser,
			ReadOnly: id.ReadOnly, OIDC: &op, ExpiresAt: id.ExpiresAt,
		},
	}, true, nil
}

// userForAccessToken reports whether raw is a token from one of the trusted
// OIDC issuers (handled) and, if so, the account it authenticates as,
// provisioning one on first use, and the identity the token asserts. A token from
// any other issuer — this app's own tokens, or anything that isn't a JWT at
// all — is left unhandled for the other paths. err is non-nil only for a
// handled token that failed verification, was revoked, or whose account
// could not be resolved.
func (s *Service) userForAccessToken(ctx context.Context, raw string) (user *domain.User, id oidc.Identity, handled bool, err error) {
	a := s.accessTokens
	if !a.Handles(raw) {
		return nil, oidc.Identity{}, false, nil
	}

	key := sha256.Sum256([]byte(raw))
	if e, ok := a.Cached(key); ok {
		// Checked on every request, so a logout applies to cached tokens
		// right away.
		if s.isRevoked(e.Identity) {
			return nil, oidc.Identity{}, true, ErrSignedOut
		}
		// Loaded every time, so a deleted account or changed role applies
		// right away rather than when the cache entry expires.
		cached, err := postgres.One[domain.User](ctx, s.db, `SELECT `+userColumns+` FROM users WHERE id = $1`, e.UserID)
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, oidc.Identity{}, true, ErrInvalidSession
		}

		if err != nil {
			return nil, oidc.Identity{}, true, err
		}

		return &cached, e.Identity, true, nil
	}

	id, expiry, hasGroups, err := a.Verify(ctx, raw)
	if err != nil {
		slog.Debug("oidc access token rejected", "err", err)
		return nil, oidc.Identity{}, true, ErrInvalidSession
	}

	if s.isRevoked(id) {
		return nil, oidc.Identity{}, true, ErrSignedOut
	}

	if s.readOnly {
		user, err = s.storedUser(ctx, id)
		return user, id, true, err
	}

	user, err = s.userForOIDCIdentity(ctx, id)
	if err != nil {
		return nil, oidc.Identity{}, true, err
	}
	// Many providers only put groups into the ID token; an access token
	// without the claim leaves the account's groups alone instead of
	// wiping them.
	if hasGroups {
		if err := s.syncOIDCGroups(ctx, user, id); err != nil {
			return nil, oidc.Identity{}, true, err
		}
	}

	s.recordSignIn(ctx, user.ID, id)
	a.Remember(key, user.ID, id, expiry)

	return user, id, true, nil
}

// storedUser returns the account linked to id's subject without writing
// anything: a new one is not stored, and the administrator role the token
// grants applies to this request only.
func (s *Service) storedUser(ctx context.Context, id oidc.Identity) (*domain.User, error) {
	user, err := postgres.One[domain.User](ctx, s.db,
		`SELECT `+userColumns+` FROM users WHERE oidc_subject = $1 ORDER BY created_at, id LIMIT 1`, id.Subject)
	if errors.Is(err, postgres.ErrNotFound) {
		user, err = domain.User{Username: provisionedUsername(id), OIDCIssuer: &id.Issuer, OIDCSubject: &id.Subject}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("get sso user: %w", err)
	}

	if id.IsAdmin != nil {
		user.IsAdmin = *id.IsAdmin
	}

	return &user, nil
}
