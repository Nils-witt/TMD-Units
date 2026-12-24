package accounts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"nilswitt.dev/tmd-kit/tokens"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// serviceTokenPrefix starts the name of a service token; the client's
// instance follows.
const serviceTokenPrefix = "auto:"

// maxServiceTokenName is tmd-kit's longest token name.
const maxServiceTokenName = 64

// ErrNotServiceUser means the service's username belongs to an account
// people sign in with or an administrator, so its tokens are refused.
var ErrNotServiceUser = errors.New("the service's account is a regular account")

// ErrServiceAccountExists means a new notification receiver's name is taken.
var ErrServiceAccountExists = errors.New("a service account with this name already exists")

// CreateNotificationReceiver creates the service account name for a third-party
// system that may only follow the stream of notifications. Unlike other service
// accounts it exists before its first token is used, so that no token of it
// ever acts with more rights. An account that exists already is
// ErrServiceAccountExists rather than restricted: a service may depend on it.
func (s *Service) CreateNotificationReceiver(ctx context.Context, name string) (*domain.User, error) {
	owner, err := tokens.ServiceOwner(strings.TrimSpace(name))
	if err != nil {
		return nil, err
	}

	user, err := postgres.One[domain.User](ctx, s.db, `
		INSERT INTO users (username, is_admin, notifications_only, created_at, updated_at)
		VALUES ($1, false, true, now(), now()) ON CONFLICT DO NOTHING
		RETURNING `+userColumns, owner)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, ErrServiceAccountExists
	}

	if err != nil {
		return nil, fmt.Errorf("create notification receiver: %w", err)
	}

	return &user, nil
}

// ReplaceServiceToken issues an API token valid for ttl to the instance
// of the service client, revoking the one that instance had before, and
// returns it with its expiry. The token is owned by the service account
// "service:<client>" (tmd-kit tokens.ServiceOwner) and acts as the account
// of that username, created on first use: not an administrator and with no
// SSO identity, so nobody can sign in as it.
func (s *Service) ReplaceServiceToken(ctx context.Context, client, instance string, ttl time.Duration) (string, time.Time, error) {
	owner, err := tokens.ServiceOwner(strings.TrimSpace(client))
	if err != nil {
		return "", time.Time{}, err
	}

	if _, err := s.ensureServiceUser(ctx, owner); err != nil {
		return "", time.Time{}, err
	}

	name := truncateRunes(serviceTokenPrefix+strings.TrimSpace(instance), maxServiceTokenName)

	secret, expiresAt, err := s.apiTokens.Replace(ctx, owner, name, ttl)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("replace service token: %w", err)
	}

	return secret, expiresAt, nil
}

// CheckServiceAccount refuses the service account name, for tmd-kit's
// service-account routes, when an account people sign in with, or an
// administrator, has its username: its tokens would never work. The account
// itself is created when one of its tokens is first used.
func (s *Service) CheckServiceAccount(ctx context.Context, name string) error {
	owner, err := tokens.ServiceOwner(name)
	if err != nil {
		return err
	}

	user, err := postgres.One[domain.User](ctx, s.db, `SELECT `+userColumns+` FROM users WHERE username = $1`, owner)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("get service account: %w", err)
	}

	if !isServiceUser(&user) {
		return fmt.Errorf("%w: %w", tokens.ErrInvalid, ErrNotServiceUser)
	}

	return nil
}

// ensureServiceUser returns the account of the service owner, creating it if
// needed. Two instances asking at once both end up with the same account.
func (s *Service) ensureServiceUser(ctx context.Context, owner string) (*domain.User, error) {
	if !s.readOnly {
		if err := s.createServiceUser(ctx, owner); err != nil {
			return nil, err
		}
	}

	user, err := postgres.One[domain.User](ctx, s.db, `SELECT `+userColumns+` FROM users WHERE username = $1`, owner)
	if s.readOnly && errors.Is(err, postgres.ErrNotFound) {
		return &domain.User{Username: owner}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("get service account: %w", err)
	}
	// An account someone made by hand under that name, or promoted, must
	// not be handed to whoever holds a token of the service account.
	if !isServiceUser(&user) {
		return nil, ErrNotServiceUser
	}

	return &user, nil
}

func (s *Service) createServiceUser(ctx context.Context, owner string) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO users (username, is_admin, created_at, updated_at)
		VALUES ($1, false, now(), now()) ON CONFLICT DO NOTHING`, owner)
	if err != nil {
		return fmt.Errorf("create service account: %w", err)
	}

	return nil
}

func isServiceUser(u *domain.User) bool { return !u.IsAdmin && !u.SSO() }
