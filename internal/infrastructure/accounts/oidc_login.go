package accounts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// LoginOIDC signs in the account linked to id, creating it on first sign-in,
// and replaces the account's groups with id.Groups. New accounts have no
// password. Without group sync (id.IsAdmin nil) they are
// not administrators, least privilege for an identity nobody has vetted yet,
// and an administrator can promote them; with it, every sign-in applies the
// role the provider's groups grant.
func (s *Service) LoginOIDC(ctx context.Context, id oidc.Identity) (string, *domain.User, time.Time, error) {
	user, err := s.userForOIDCIdentity(ctx, id)
	if err != nil {
		return "", nil, time.Time{}, err
	}

	if err := s.syncOIDCGroups(ctx, user, id); err != nil {
		return "", nil, time.Time{}, err
	}

	session, err := s.createSession(ctx, domain.Session{UserID: user.ID}, s.sessionTTL)
	if err != nil {
		return "", nil, time.Time{}, err
	}

	return session.token, user, session.ExpiresAt, nil
}

// syncOIDCGroups makes the user a member of exactly the provider's groups,
// creating groups seen for the first time, and with group sync of the
// administrator role applies the role they grant.
func (s *Service) syncOIDCGroups(ctx context.Context, user *domain.User, id oidc.Identity) error {
	adminChanged := id.IsAdmin != nil && user.IsAdmin != *id.IsAdmin

	var groups []domain.Group

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		if groups, err = ensureGroups(ctx, tx, id.Groups); err != nil {
			return err
		}

		ids := make([]uint, len(groups))
		for i, g := range groups {
			ids[i] = g.ID
		}

		if _, err := tx.Exec(ctx, `DELETE FROM user_groups WHERE user_id = $1 AND group_id <> ALL($2)`, user.ID, ids); err != nil {
			return err
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO user_groups (user_id, group_id) SELECT $1, unnest($2::bigint[])
			ON CONFLICT DO NOTHING`, user.ID, ids)
		if err != nil {
			return err
		}

		if adminChanged {
			_, err = tx.Exec(ctx, `UPDATE users SET is_admin = $2, updated_at = now() WHERE id = $1`, user.ID, *id.IsAdmin)
		}

		return err
	})
	if err != nil {
		return fmt.Errorf("sync oidc groups of %q: %w", user.Username, err)
	}

	user.Groups = groups
	if adminChanged {
		user.IsAdmin = *id.IsAdmin
		slog.Info("administrator role synced from oidc groups", "user", user.Username, "isAdmin", user.IsAdmin)
	}

	return nil
}

// ensureGroups returns the groups with the given names, sorted by name,
// creating those that don't exist yet.
func ensureGroups(ctx context.Context, tx pgx.Tx, names []string) ([]domain.Group, error) {
	if len(names) == 0 {
		return []domain.Group{}, nil
	}

	find := func() ([]domain.Group, error) {
		return postgres.All[domain.Group](ctx, tx, `SELECT `+groupColumns+` FROM groups WHERE name = ANY($1) ORDER BY name`, names)
	}

	groups, err := find()
	if err != nil || len(groups) == len(names) {
		return groups, err
	}

	var missing []string

	for _, name := range names {
		if !slices.ContainsFunc(groups, func(g domain.Group) bool { return g.Name == name }) {
			missing = append(missing, name)
		}
	}
	// A concurrent sign-in may create the same group first.
	_, err = tx.Exec(ctx, `
		INSERT INTO groups (name, created_at, updated_at) SELECT unnest($1::text[]), now(), now()
		ON CONFLICT (name) DO NOTHING`, missing)
	if err != nil {
		return nil, err
	}

	return find()
}

// userForOIDCIdentity returns the account linked to id's subject, creating
// it on first sign-in. The issuer is deliberately not part of the key: every
// trusted issuer (the login provider and any additional access-token
// issuers) is assumed to share one subject namespace, so the same subject
// arriving via different issuers is the same account. If more than one
// account is linked to the subject — possible for accounts provisioned
// while they were keyed by issuer and subject, or by concurrent first
// sign-ins via different issuers — the oldest one wins, consistently. The
// issuer is recorded as the one the account was first seen from.
func (s *Service) userForOIDCIdentity(ctx context.Context, id oidc.Identity) (*domain.User, error) {
	find := func() (*domain.User, error) {
		user, err := postgres.One[domain.User](ctx, s.db,
			`SELECT `+userColumns+` FROM users WHERE oidc_subject = $1 ORDER BY created_at, id LIMIT 1`, id.Subject)
		if err != nil {
			return nil, err
		}

		return &user, nil
	}

	user, err := find()
	if !errors.Is(err, postgres.ErrNotFound) {
		return user, err
	}

	username := provisionedUsername(id)

	for attempt := 0; ; attempt++ {
		now := time.Now()
		user = &domain.User{Username: username, OIDCIssuer: &id.Issuer, OIDCSubject: &id.Subject, CreatedAt: now, UpdatedAt: now}

		err = s.db.QueryRow(ctx, `
			INSERT INTO users (username, password_hash, is_admin, oidc_issuer, oidc_subject, created_at, updated_at)
			VALUES ($1, '', false, $2, $3, $4, $4) RETURNING id`,
			user.Username, user.OIDCIssuer, user.OIDCSubject, now).Scan(&user.ID)
		if !postgres.IsUniqueViolation(err) || attempt == 2 {
			break
		}
		// Either a concurrent first sign-in of the same identity won the
		// race, or the username belongs to someone else.
		if existing, findErr := find(); findErr == nil {
			return existing, nil
		}

		suffix, sErr := randomSuffix()
		if sErr != nil {
			return nil, sErr
		}

		username = truncateRunes(provisionedUsername(id), MaxUsernameLength-len(suffix)-1) + "-" + suffix
	}

	if err != nil {
		return nil, fmt.Errorf("provision sso user: %w", err)
	}

	return user, nil
}

// provisionedUsername picks a readable username for a new SSO account.
func provisionedUsername(id oidc.Identity) string {
	for _, v := range []string{id.PreferredUsername, id.Email, id.Subject} {
		if v, err := normalizeUsername(v); err == nil {
			return v
		}
	}

	return truncateRunes(id.Subject, MaxUsernameLength)
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}

	return string([]rune(s)[:n])
}

func randomSuffix() (string, error) {
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate username suffix: %w", err)
	}

	return hex.EncodeToString(b), nil
}
