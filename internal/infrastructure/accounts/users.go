package accounts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// Account limits.
const (
	MinPasswordLength = 8
	// MaxPasswordBytes is bcrypt's input limit; longer passwords can't be hashed.
	MaxPasswordBytes  = 72
	MaxUsernameLength = 64
)

// Account errors.
var (
	ErrUserNotFound     = errors.New("user not found")
	ErrUsernameTaken    = errors.New("username is already taken")
	ErrInvalidUsername  = fmt.Errorf("username must be 1 to %d characters", MaxUsernameLength)
	ErrPasswordTooShort = fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	ErrPasswordTooLong  = fmt.Errorf("password must be at most %d bytes", MaxPasswordBytes)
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

// CreateUser creates a local account that signs in with a password.
func (s *Service) CreateUser(ctx context.Context, username, password string, isAdmin bool) (*domain.User, error) {
	if err := validatePassword(password); err != nil {
		return nil, err
	}

	return s.createUser(ctx, username, password, isAdmin)
}

// createUser skips the password policy, so the bootstrap admin can use
// whatever ADMIN_PASSWORD the operator set.
func (s *Service) createUser(ctx context.Context, username, password string, isAdmin bool) (*domain.User, error) {
	username, err := normalizeUsername(username)
	if err != nil {
		return nil, err
	}

	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	user := &domain.User{Username: username, PasswordHash: hash, IsAdmin: isAdmin, CreatedAt: now, UpdatedAt: now, Groups: []domain.Group{}}

	err = s.db.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, is_admin, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $4) RETURNING id`,
		user.Username, user.PasswordHash, user.IsAdmin, now).Scan(&user.ID)
	if err != nil {
		if postgres.IsUniqueViolation(err) {
			return nil, ErrUsernameTaken
		}

		return nil, fmt.Errorf("create user: %w", err)
	}

	return user, nil
}

// UpdateUser sets the user's administrator role and, if password is not
// empty, replaces their password. A new password ends the user's existing
// sessions, so a leaked password stops working everywhere at once.
func (s *Service) UpdateUser(ctx context.Context, id uint, isAdmin bool, password string) (*domain.User, error) {
	var hash string

	if password != "" {
		if err := validatePassword(password); err != nil {
			return nil, err
		}

		var err error
		if hash, err = HashPassword(password); err != nil {
			return nil, err
		}
	}

	var user *domain.User

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		if user, err = getUser(ctx, tx, id, " FOR UPDATE"); err != nil {
			return err
		}

		user.IsAdmin = isAdmin
		user.UpdatedAt = time.Now()

		if hash != "" {
			user.PasswordHash = hash

			if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
				return err
			}
		}
		// Memberships only change at SSO sign-in.
		_, err = tx.Exec(ctx, `UPDATE users SET is_admin = $2, password_hash = $3, updated_at = $4 WHERE id = $1`,
			id, user.IsAdmin, user.PasswordHash, user.UpdatedAt)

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

// DeleteUser removes the user and returns them as they were; their sessions
// go with them (ON DELETE CASCADE).
func (s *Service) DeleteUser(ctx context.Context, id uint) (*domain.User, error) {
	user, err := postgres.One[domain.User](ctx, s.db, `DELETE FROM users WHERE id = $1 RETURNING `+userColumns, id)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, ErrUserNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("delete user %d: %w", id, err)
	}

	return &user, nil
}

func normalizeUsername(username string) (string, error) {
	username = strings.TrimSpace(username)
	if username == "" || utf8.RuneCountInString(username) > MaxUsernameLength {
		return "", ErrInvalidUsername
	}

	return username, nil
}

func validatePassword(password string) error {
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return ErrPasswordTooShort
	}

	if len(password) > MaxPasswordBytes {
		return ErrPasswordTooLong
	}

	return nil
}
