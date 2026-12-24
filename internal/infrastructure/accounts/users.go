package accounts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"nilswitt.dev/tmd-kit/tokens"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// MaxUsernameLength bounds the usernames of provisioned accounts.
const MaxUsernameLength = 64

// Account errors.
var (
	ErrUserNotFound    = errors.New("user not found")
	ErrInvalidUsername = fmt.Errorf("username must be 1 to %d characters", MaxUsernameLength)
)

// ListUsers returns all accounts with their groups, ordered by username.
func (s *Service) ListUsers(ctx context.Context) ([]domain.User, error) {
	users, err := postgres.All[domain.User](ctx, s.db, `SELECT `+userColumns+` FROM users ORDER BY username`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}

	if err := loadUserGroups(ctx, s.db, users); err != nil {
		return nil, err
	}

	return users, nil
}

// GetUser returns the account with id and its groups, or ErrUserNotFound.
func (s *Service) GetUser(ctx context.Context, id uint) (*domain.User, error) {
	return getUser(ctx, s.db, id, "")
}

// UpdateUser sets the user's administrator role. With ADMIN_GROUP set, the
// next request of an SSO account brings it back in line with the
// provider's groups.
func (s *Service) UpdateUser(ctx context.Context, id uint, isAdmin bool) (*domain.User, error) {
	var user *domain.User

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		if user, err = getUser(ctx, tx, id, " FOR UPDATE"); err != nil {
			return err
		}

		user.IsAdmin = isAdmin
		user.UpdatedAt = time.Now()
		// Memberships only change with the provider's tokens.
		_, err = tx.Exec(ctx, `UPDATE users SET is_admin = $2, updated_at = $3 WHERE id = $1`,
			id, user.IsAdmin, user.UpdatedAt)

		return err
	})
	if errors.Is(err, ErrUserNotFound) {
		return nil, err
	}

	if err != nil {
		return nil, fmt.Errorf("update user %d: %w", id, err)
	}

	return user, nil
}

// DeleteUser removes the user and returns them as they were; their API
// tokens go with them (ON DELETE CASCADE).
func (s *Service) DeleteUser(ctx context.Context, id uint) (*domain.User, error) {
	if err := s.revokeNotificationReceiver(ctx, id); err != nil {
		return nil, err
	}

	user, err := postgres.One[domain.User](ctx, s.db, `DELETE FROM users WHERE id = $1 RETURNING `+userColumns, id)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, ErrUserNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("delete user %d: %w", id, err)
	}
	// Otherwise the tokens would work again once the person signs in anew,
	// or a service's next token request recreates its account.
	if owner := tokenOwner(&user); owner != "" {
		if _, err := s.RevokeOwner(ctx, owner); err != nil {
			slog.Error("the deleted user's api tokens were not revoked", "user", user.Username, "err", err)
		}
	}

	return &user, nil
}

// revokeNotificationReceiver revokes the tokens of the user with id if they are an
// notification receiver. It has to succeed before the account goes: a token left
// over would recreate it as a service account with full access.
func (s *Service) revokeNotificationReceiver(ctx context.Context, id uint) error {
	user, err := s.GetUser(ctx, id)
	if err != nil {
		return err
	}

	if !user.NotificationsOnly {
		return nil
	}

	_, err = s.RevokeOwner(ctx, user.Username)

	return err
}

// tokenOwner returns the owner of user's API tokens: the OIDC subject of a
// person, the username of a service account, or "" for an account that
// owns none.
func tokenOwner(u *domain.User) string {
	if u.OIDCSubject != nil {
		return *u.OIDCSubject
	}

	if tokens.OwnerKindOf(u.Username) == tokens.OwnerService {
		return u.Username
	}

	return ""
}

func normalizeUsername(username string) (string, error) {
	username = strings.TrimSpace(username)
	if username == "" || utf8.RuneCountInString(username) > MaxUsernameLength {
		return "", ErrInvalidUsername
	}

	return username, nil
}
