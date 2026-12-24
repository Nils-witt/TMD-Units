package accounts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"nilswitt.dev/tmd-kit/proxyauth"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// ErrUnknownCertificateUser rejects a client certificate that names no
// account.
var ErrUnknownCertificateUser = errors.New("unknown client certificate user")

// UserForCertificate returns the account a client certificate names by its
// common name, compared with the username or email address as match says,
// ignoring case as in every TMD service. A name several accounts have belongs
// to none, unless it is exactly one's username. Accounts without an OIDC
// subject are never found, as no person holds them, nor are disabled ones.
func (s *Service) UserForCertificate(ctx context.Context, match proxyauth.Match, name string) (*domain.User, error) {
	condition := `lower(u.username) = lower($1)`
	if match == proxyauth.MatchEmail {
		condition = `u.email <> '' AND lower(u.email) = lower($1)`
	}

	// Of the accounts linked to one subject, only the oldest is signed in to
	// (see userForOIDCIdentity).
	users, err := postgres.All[domain.User](ctx, s.db, `
		SELECT `+userColumnsOf+` FROM users u
		WHERE `+condition+` AND u.oidc_subject <> '' AND u.disabled_at IS NULL AND NOT u.notifications_only
			AND NOT EXISTS (
				SELECT 1 FROM users o
				WHERE o.oidc_subject = u.oidc_subject AND (o.created_at, o.id) < (u.created_at, u.id)
			)`, name)
	if err != nil {
		return nil, fmt.Errorf("find the user of a certificate: %w", err)
	}

	if len(users) == 1 {
		return &users[0], nil
	}

	if match != proxyauth.MatchEmail {
		for i := range users {
			if users[i].Username == name {
				return &users[i], nil
			}
		}
	}

	return nil, ErrUnknownCertificateUser
}

// recordSignIn keeps the email address of a verified access token for the
// certificates that name it, and enables a user disabled before the token was
// issued: the provider lets them in again. An issuer whose tokens may only
// read has no say in either, and a token without the email claim leaves the
// address alone. A failure is only logged: it doesn't concern the request.
func (s *Service) recordSignIn(ctx context.Context, userID uint, id oidc.Identity) {
	if id.ReadOnly {
		return
	}

	_, err := s.db.Exec(ctx, `
		UPDATE users SET
			email = CASE WHEN $2::text = '' THEN email ELSE $2::text END,
			disabled_at = CASE WHEN disabled_at < $3::timestamptz THEN NULL ELSE disabled_at END
		WHERE id = $1 AND (($2::text <> '' AND email <> $2::text) OR disabled_at < $3::timestamptz)`,
		userID, id.Email, id.IssuedAt)
	if err != nil {
		slog.ErrorContext(ctx, "failed to record a sign-in", "userId", userID, "err", err)
	}
}

// DisableUser keeps client certificates from finding the accounts of subject,
// disabled in the directory at at, until a newer access token. A subject
// without an account needs nothing: only a token issued before at could still
// create one, and it expires soon.
func (s *Service) DisableUser(ctx context.Context, subject string, at time.Time) error {
	if _, err := s.db.Exec(ctx, `UPDATE users SET disabled_at = $2 WHERE oidc_subject = $1 AND oidc_subject <> ''`, subject, at); err != nil {
		return fmt.Errorf("disable user %s: %w", subject, err)
	}

	return nil
}
