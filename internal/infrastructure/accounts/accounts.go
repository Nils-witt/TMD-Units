// Package accounts handles the accounts behind the credentials this server
// accepts, on PostgreSQL: the provider's access tokens, tmd-kit's static API
// tokens ("tmd_units_api_…") and the RS256 API keys of syncing instances.
// The tokens themselves are tmd-kit's (tokens/apitoken); this package maps
// their owners to accounts.
package accounts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	kitauth "nilswitt.dev/tmd-kit/auth"
	"nilswitt.dev/tmd-kit/tokens"
	"nilswitt.dev/tmd-kit/tokens/apitoken"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// TokenService is the name of this server in its tokens, "tmd_units_api_…".
const TokenService = "units"

// Errors returned by the Service.
var (
	ErrInvalidSession = errors.New("invalid or expired session")
	// ErrSignedOut rejects an access token a back-channel logout revoked.
	ErrSignedOut = errors.New("oidc access token revoked: the user signed out")
)

// Service manages the accounts behind the accepted credentials.
type Service struct {
	db        *pgxpool.Pool
	apiTokens *apitoken.Service
	owners    *tokens.Store
	// accessTokens, if set, also accepts OIDC access tokens (see
	// SetOIDCAccessTokens), unless revoked says a logout revoked them.
	accessTokens *oidc.AccessTokens
	revoked      Revocations
	// readOnly is set at a read-only cache: the accounts are the cloud's.
	readOnly bool
}

// Revocations tells which access tokens a sign-out at the provider revoked
// (logout.Service).
type Revocations interface {
	Revoked(subject, sid string, issuedAt time.Time) bool
}

// Caller is who a request authenticated as.
type Caller struct {
	User *domain.User
	// ReadOnly is set for the access tokens of a read-only issuer.
	ReadOnly bool
	// Principal is the caller for tmd-kit's token routes (tokenhttp); nil
	// for an API key, which manages no tokens.
	Principal *kitauth.Principal
}

// NewService returns a Service on db whose static API tokens apiTokens
// issues and checks.
func NewService(db *pgxpool.Pool, apiTokens *apitoken.Service) *Service {
	return &Service{db: db, apiTokens: apiTokens, owners: tokens.NewStore(db)}
}

// SetReadOnly keeps the Service from writing accounts if readOnly is set, for
// a read-only cache.
// Whoever has none there, as they never signed in at the cloud, acts as an
// account that is not stored.
func (s *Service) SetReadOnly(readOnly bool) { s.readOnly = readOnly }

// HasAdmin reports whether any account has the administrator role.
func (s *Service) HasAdmin(ctx context.Context) (bool, error) {
	return postgres.Exists(ctx, s.db, `SELECT EXISTS (SELECT 1 FROM users WHERE is_admin)`)
}

// UserForToken is Authenticate's account only.
func (s *Service) UserForToken(ctx context.Context, token string) (*domain.User, error) {
	c, err := s.Authenticate(ctx, token)
	return c.User, err
}

// Authenticate returns who token authenticates: a trusted provider's access
// token (see userForAccessToken), a static API token of this server (see
// userForAPIToken), or a JWT signed with a registered API key (see
// userForAPIKey). Anything else fails with ErrInvalidSession.
func (s *Service) Authenticate(ctx context.Context, token string) (Caller, error) {
	if c, handled, err := s.callerForAccessToken(ctx, token); handled {
		return c, err
	}

	if tokens.HasKind(token, TokenService, tokens.KindAPI) {
		return s.callerForAPIToken(ctx, token)
	}

	if user, handled, err := s.userForAPIKey(ctx, token); handled {
		return Caller{User: user}, err
	}

	return Caller{}, ErrInvalidSession
}

// callerForAPIToken authenticates the static API token raw as the account of
// its owner.
func (s *Service) callerForAPIToken(ctx context.Context, raw string) (Caller, error) {
	t, err := s.apiTokens.Authenticate(ctx, raw)
	if errors.Is(err, tokens.ErrUnauthenticated) {
		return Caller{}, ErrInvalidSession
	}

	if err != nil {
		return Caller{}, fmt.Errorf("authenticate api token: %w", err)
	}

	user, err := s.userForOwner(ctx, t.Owner)
	if err != nil {
		return Caller{}, err
	}

	p := kitauth.Principal{
		Method: kitauth.MethodAPIToken, Subject: t.Owner, OwnerKind: t.OwnerKind, TokenID: t.ID,
	}
	if t.ExpiresAt != nil {
		p.ExpiresAt = *t.ExpiresAt
	}

	return Caller{User: user, Principal: &p}, nil
}

// userForOwner returns the account a token's owner acts as: a service
// account's, created on first use (see ensureServiceUser), or the account
// linked to a user's OIDC subject, picked as a sign-in does (see
// userForOIDCIdentity). A user's account is never provisioned from a token,
// only from a sign-in, so the token of a deleted account fails.
func (s *Service) userForOwner(ctx context.Context, owner string) (*domain.User, error) {
	if tokens.OwnerKindOf(owner) == tokens.OwnerService {
		return s.ensureServiceUser(ctx, owner)
	}

	user, err := postgres.One[domain.User](ctx, s.db,
		`SELECT `+userColumns+` FROM users WHERE oidc_subject = $1 ORDER BY created_at, id LIMIT 1`, owner)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, ErrInvalidSession
	}

	if err != nil {
		return nil, fmt.Errorf("resolve token owner: %w", err)
	}

	return &user, nil
}

// RevokeOwner revokes every token of owner, an OIDC subject or a service
// account; userbus calls it for the users the directory disabled.
func (s *Service) RevokeOwner(ctx context.Context, owner string) (int64, error) {
	n, err := s.owners.RevokeOwner(ctx, owner)
	if err != nil {
		return 0, fmt.Errorf("revoke tokens of %s: %w", owner, err)
	}

	return n, nil
}
