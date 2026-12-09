package accounts

import (
	"context"
	"errors"
	"fmt"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// The columns of the rows the auth queries scan, in the domain types' field order;
// userColumnsOf qualifies the user columns for queries that join users in.
const (
	userColumns    = `id, username, password_hash, is_admin, oidc_issuer, oidc_subject, created_at, updated_at`
	userColumnsOf  = `u.id, u.username, u.password_hash, u.is_admin, u.oidc_issuer, u.oidc_subject, u.created_at, u.updated_at`
	sessionColumns = `id, token_hash, user_id, expires_at, api_token, name, created_at`
	groupColumns   = `id, name, created_at, updated_at`
	apiKeyColumns  = `id, user_id, name, public_key_pem, created_at, last_used_at` //nolint:gosec // G101: column names, no credential.
)

// getUser returns the account with id and its groups, or ErrUserNotFound.
// With FOR UPDATE in lock, the row stays locked until q's transaction ends.
func getUser(ctx context.Context, q postgres.Querier, id uint, lock string) (*domain.User, error) {
	user, err := postgres.One[domain.User](ctx, q, `SELECT `+userColumns+` FROM users WHERE id = $1`+lock, id)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, ErrUserNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("get user %d: %w", id, err)
	}

	users := []domain.User{user}
	if err := loadUserGroups(ctx, q, users); err != nil {
		return nil, err
	}

	return &users[0], nil
}

// loadUserGroups sets the Groups of users, by name, in one query.
func loadUserGroups(ctx context.Context, q postgres.Querier, users []domain.User) error {
	if len(users) == 0 {
		return nil
	}

	ids := make([]uint, len(users))
	for i, u := range users {
		ids[i] = u.ID
	}

	type membership struct {
		UserID uint `db:"user_id"`
		domain.Group
	}

	rows, err := postgres.All[membership](ctx, q, `
		SELECT ug.user_id, g.id, g.name, g.created_at, g.updated_at
		FROM user_groups ug JOIN groups g ON g.id = ug.group_id
		WHERE ug.user_id = ANY($1)
		ORDER BY g.name`, ids)
	if err != nil {
		return fmt.Errorf("load groups of users: %w", err)
	}

	byUser := make(map[uint][]domain.Group, len(users))
	for _, r := range rows {
		byUser[r.UserID] = append(byUser[r.UserID], r.Group)
	}
	// Never nil, so the API lists no groups as [] like it did with GORM's
	// preloading.
	for i := range users {
		users[i].Groups = byUser[users[i].ID]
		if users[i].Groups == nil {
			users[i].Groups = []domain.Group{}
		}
	}

	return nil
}
