// Package accounts handles accounts, API tokens and keys, and the accounts
// of the OIDC access tokens, on PostgreSQL. It is not split into use case
// and store: the API tokens it is mostly about are to be replaced by
// tmd-kit tokens.
package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// Errors returned by the Service.
var (
	ErrInvalidSession   = errors.New("invalid or expired session")
	ErrInvalidTokenTTL  = fmt.Errorf("token lifetime must be between %s and %s", MinTokenTTL, MaxTokenTTL)
	ErrInvalidTokenName = fmt.Errorf("token name must be 1 to %d characters", MaxTokenNameLength)
	ErrTokenNotFound    = errors.New("token not found")
	// ErrSignedOut rejects an access token a back-channel logout revoked.
	ErrSignedOut = errors.New("oidc access token revoked: the user signed out")
)

// Bounds of an API token's lifetime (see CreateToken).
const (
	MinTokenTTL = time.Minute
	MaxTokenTTL = 10 * 365 * 24 * time.Hour

	MaxTokenNameLength = 64
)

// Service manages accounts and API tokens.
type Service struct {
	db     *pgxpool.Pool
	tokens *tokenSigner
	// accessTokens, if set, also accepts OIDC access tokens (see
	// SetOIDCAccessTokens), unless revoked says a logout revoked them.
	accessTokens *oidc.AccessTokens
	revoked      Revocations
}

// Revocations tells which access tokens a sign-out at the provider revoked
// (logout.Service).
type Revocations interface {
	Revoked(subject, sid string, issuedAt time.Time) bool
}

// NewService signs API tokens with jwtSecret, which must be at least
// MinJWTSecretLength bytes long.
func NewService(db *pgxpool.Pool, jwtSecret []byte) (*Service, error) {
	tokens, err := newTokenSigner(jwtSecret)
	if err != nil {
		return nil, err
	}

	return &Service{db: db, tokens: tokens}, nil
}

// HasAdmin reports whether any account has the administrator role.
func (s *Service) HasAdmin(ctx context.Context) (bool, error) {
	return postgres.Exists(ctx, s.db, `SELECT EXISTS (SELECT 1 FROM users WHERE is_admin)`)
}

// CreateToken issues a named access token for the user with id that is
// valid for ttl, e.g. for a device or integration acting as that user. It
// ends when it is revoked (RevokeToken) or the user is deleted.
func (s *Service) CreateToken(ctx context.Context, id uint, name string, ttl time.Duration) (string, *domain.Session, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxTokenNameLength {
		return "", nil, ErrInvalidTokenName
	}

	if ttl < MinTokenTTL || ttl > MaxTokenTTL {
		return "", nil, ErrInvalidTokenTTL
	}

	user, err := s.GetUser(ctx, id)
	if err != nil {
		return "", nil, err
	}

	session, err := s.createSession(ctx, domain.Session{UserID: user.ID, APIToken: true, Name: name}, ttl)
	if err != nil {
		return "", nil, err
	}

	session.User = *user

	return session.token, &session.Session, nil
}

// ListTokens returns the user's unexpired API tokens, newest first. Their
// token values are not stored, so only the metadata can be listed.
func (s *Service) ListTokens(ctx context.Context, userID uint) ([]domain.Session, error) {
	if _, err := s.GetUser(ctx, userID); err != nil {
		return nil, err
	}

	tokens, err := postgres.All[domain.Session](ctx, s.db, `
		SELECT `+sessionColumns+` FROM sessions
		WHERE user_id = $1 AND api_token AND expires_at > now()
		ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list tokens of user %d: %w", userID, err)
	}

	return tokens, nil
}

// RevokeToken ends the user's API token with tokenID and returns it as it
// was.
func (s *Service) RevokeToken(ctx context.Context, userID, tokenID uint) (*domain.Session, error) {
	token, err := postgres.One[domain.Session](ctx, s.db,
		`DELETE FROM sessions WHERE id = $1 AND user_id = $2 AND api_token RETURNING `+sessionColumns, tokenID, userID)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, ErrTokenNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("revoke token %d: %w", tokenID, err)
	}

	return &token, nil
}

// newSession is a stored session together with its access token.
type newSession struct {
	domain.Session
	token string
}

// createSession stores session, valid for ttl from now, and returns it with
// an access token. The token's "jti" is the session's random ID, of which
// only a hash is stored, so a database leak does not expose live sessions.
func (s *Service) createSession(ctx context.Context, session domain.Session, ttl time.Duration) (*newSession, error) {
	return s.createSessionIn(ctx, s.db, session, ttl)
}

// createSessionIn is createSession within db, e.g. a transaction.
func (s *Service) createSessionIn(ctx context.Context, db postgres.Querier, session domain.Session, ttl time.Duration) (*newSession, error) {
	sessionID, err := newSessionID()
	if err != nil {
		return nil, err
	}

	now := time.Now()
	session.TokenHash = hashToken(sessionID)
	// JWT times have second precision; truncating keeps the token's expiry
	// and the session's in step.
	session.ExpiresAt = now.Add(ttl).Truncate(time.Second)
	session.CreatedAt = now

	token, err := s.tokens.sign(sessionID, session.UserID, now, session.ExpiresAt)
	if err != nil {
		return nil, err
	}

	err = db.QueryRow(ctx, `
		INSERT INTO sessions (token_hash, user_id, expires_at, api_token, name, created_at)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		session.TokenHash, session.UserID, session.ExpiresAt, session.APIToken, session.Name, session.CreatedAt).Scan(&session.ID)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	return &newSession{Session: session, token: token}, nil
}

// UserForToken is Authenticate without the read-only flag.
func (s *Service) UserForToken(ctx context.Context, token string) (*domain.User, error) {
	user, _, err := s.Authenticate(ctx, token)
	return user, err
}

// Authenticate returns the account token authenticates as, and whether the
// token may only read. A trusted OIDC provider's access token is accepted
// (see userForAccessToken), a JWT signed with a registered API key (see
// userForAPIKey), and an API token of this server: a validly signed one
// only counts while its row in sessions exists, so revoking it works. This
// runs on every authenticated request, so the user is fetched with a JOIN
// in one round trip.
func (s *Service) Authenticate(ctx context.Context, token string) (*domain.User, bool, error) {
	if user, readOnly, handled, err := s.userForAccessToken(ctx, token); handled {
		return user, readOnly, err
	}

	if user, handled, err := s.userForAPIKey(ctx, token); handled {
		return user, false, err
	}

	sessionID, userID, err := s.tokens.verify(token)
	if err != nil {
		return nil, false, err
	}

	user, err := postgres.One[domain.User](ctx, s.db, `
		SELECT `+userColumnsOf+` FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.user_id = $2 AND s.expires_at > now()`,
		hashToken(sessionID), userID)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, false, ErrInvalidSession
	}

	if err != nil {
		return nil, false, err
	}

	return &user, false, nil
}

// CleanupExpiredSessions periodically deletes expired API tokens until ctx
// is done.
func (s *Service) CleanupExpiredSessions(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`); err != nil {
				slog.Error("cleanup expired sessions", "err", err)
			}
		}
	}
}

func newSessionID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate session ID: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
