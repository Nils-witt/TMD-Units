// Package accounts handles accounts, sessions, API tokens and keys, and the
// OIDC and access-token sign-ins, on PostgreSQL. It is not split into use
// case and store: the local logins and sessions it is mostly about are to
// be replaced by tmd-kit oidcauth and tokens.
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
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// Errors returned by the Service.
var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrInvalidSession     = errors.New("invalid or expired session")
	// ErrAdminPasswordRequired means no administrator exists and there is no
	// ADMIN_PASSWORD to create one with.
	ErrAdminPasswordRequired = errors.New("no administrator exists: set ADMIN_PASSWORD to create the ADMIN_USERNAME account")
	ErrInvalidTokenTTL       = fmt.Errorf("token lifetime must be between %s and %s", MinTokenTTL, MaxTokenTTL)
	ErrInvalidTokenName      = fmt.Errorf("token name must be 1 to %d characters", MaxTokenNameLength)
	ErrTokenNotFound         = errors.New("token not found")
)

// Bounds of an API token's lifetime (see CreateToken).
const (
	MinTokenTTL = time.Minute
	MaxTokenTTL = 10 * 365 * 24 * time.Hour

	MaxTokenNameLength = 64
)

// dummyHash is compared against when a username does not exist, so that
// login timing does not reveal which usernames are registered. It is computed
// on first use rather than at package init to keep bcrypt off the startup path.
var dummyHash = sync.OnceValue(func() []byte {
	hash, _ := bcrypt.GenerateFromPassword([]byte("dummy-password"), bcrypt.DefaultCost)
	return hash
})

// Service manages accounts, sessions and API tokens.
type Service struct {
	db         *pgxpool.Pool
	sessionTTL time.Duration
	tokens     *tokenSigner
	// accessTokens, if set, also accepts OIDC access tokens (see
	// SetOIDCAccessTokens).
	accessTokens *oidc.AccessTokens
}

// NewService signs access tokens with jwtSecret, which must be at least
// MinJWTSecretLength bytes long.
func NewService(db *pgxpool.Pool, sessionTTL time.Duration, jwtSecret []byte) (*Service, error) {
	tokens, err := newTokenSigner(jwtSecret)
	if err != nil {
		return nil, err
	}

	return &Service{db: db, sessionTTL: sessionTTL, tokens: tokens}, nil
}

// HashPassword returns the bcrypt hash of password.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}

	return string(hash), nil
}

// EnsureAdmin creates username as an administrator with password if no
// account has the role, so there is always someone who can manage users. It
// never promotes an existing account: that could be an SSO account, whose
// username a user at the provider may have picked. It reports whether it
// created the account, ErrAdminPasswordRequired if one is needed but password
// is empty, and ErrUsernameTaken if username belongs to another account.
func (s *Service) EnsureAdmin(ctx context.Context, username, password string) (bool, error) {
	if ok, err := s.HasAdmin(ctx); ok || err != nil {
		return false, err
	}

	if password == "" {
		return false, ErrAdminPasswordRequired
	}
	// Checked up front so the expected case doesn't log a failed INSERT.
	taken, err := postgres.Exists(ctx, s.db, `SELECT EXISTS (SELECT 1 FROM users WHERE username = $1)`, strings.TrimSpace(username))
	if err != nil {
		return false, err
	}

	if taken {
		return false, ErrUsernameTaken
	}

	if _, err := s.createUser(ctx, username, password, true); err != nil {
		return false, err
	}

	return true, nil
}

// HasAdmin reports whether any account has the administrator role.
func (s *Service) HasAdmin(ctx context.Context) (bool, error) {
	return postgres.Exists(ctx, s.db, `SELECT EXISTS (SELECT 1 FROM users WHERE is_admin)`)
}

// Login verifies credentials and creates a new session. It returns the
// session's access token (a JWT to be sent to the client) and its expiry.
func (s *Service) Login(ctx context.Context, username, password string) (string, *domain.User, time.Time, error) {
	user, err := postgres.One[domain.User](ctx, s.db, `SELECT `+userColumns+` FROM users WHERE username = $1`, strings.TrimSpace(username))
	if err == nil {
		users := []domain.User{user}
		err = loadUserGroups(ctx, s.db, users)
		user = users[0]
	}

	if errors.Is(err, postgres.ErrNotFound) || (err == nil && !user.HasPassword()) {
		// SSO-only accounts have no password; compare anyway so they are
		// indistinguishable by timing from unknown usernames.
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return "", nil, time.Time{}, ErrInvalidCredentials
	}

	if err != nil {
		return "", nil, time.Time{}, err
	}

	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return "", nil, time.Time{}, ErrInvalidCredentials
	}

	session, err := s.createSession(ctx, domain.Session{UserID: user.ID}, s.sessionTTL)
	if err != nil {
		return "", nil, time.Time{}, err
	}

	return session.token, &user, session.ExpiresAt, nil
}

// CreateToken issues a named access token for the user with id that is
// valid for ttl, e.g. for a device or integration acting as that user. It
// ends when it is revoked (RevokeToken), the user is deleted or their
// password is changed.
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
// was. Sign-in sessions can't be revoked this way.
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

// Logout ends the session of an access token and returns the user it
// belonged to. A token without a session to end — invalid, expired, or an
// OIDC access token, which never has one — returns a nil user, not an error.
func (s *Service) Logout(ctx context.Context, token string) (*domain.User, error) {
	sessionID, _, err := s.tokens.verify(token)
	if err != nil {
		return nil, nil //nolint:nilerr // no session to end is not an error (see above)
	}

	var userID uint

	err = s.db.QueryRow(ctx, `DELETE FROM sessions WHERE token_hash = $1 AND expires_at > now() RETURNING user_id`,
		hashToken(sessionID)).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("delete session: %w", err)
	}

	user, err := s.GetUser(ctx, userID)
	if errors.Is(err, ErrUserNotFound) {
		return nil, nil
	}

	return user, err
}

// UserForToken verifies an access token and resolves its session to the
// user. A validly signed token only counts while its session exists, so
// logout and password resets revoke it. This runs on every authenticated
// request, so the user is fetched with a JOIN in one round trip. With SetOIDCAccessTokens, a trusted OIDC
// provider's access token is accepted too (see userForAccessToken), and a
// JWT signed with a registered API key always is (see userForAPIKey).
func (s *Service) UserForToken(ctx context.Context, token string) (*domain.User, error) {
	if user, handled, err := s.userForAccessToken(ctx, token); handled {
		return user, err
	}

	if user, handled, err := s.userForAPIKey(ctx, token); handled {
		return user, err
	}

	sessionID, userID, err := s.tokens.verify(token)
	if err != nil {
		return nil, err
	}

	user, err := postgres.One[domain.User](ctx, s.db, `
		SELECT `+userColumnsOf+` FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.user_id = $2 AND s.expires_at > now()`,
		hashToken(sessionID), userID)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, ErrInvalidSession
	}

	if err != nil {
		return nil, err
	}

	return &user, nil
}

// CleanupExpiredSessions periodically deletes expired sessions until ctx is done.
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
