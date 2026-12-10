package accounts

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"nilswitt.dev/tmd-units/internal/domain"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

const (
	// MinAPIKeyBits is the smallest accepted RSA modulus of an API key.
	MinAPIKeyBits = 2048
	// MaxAPIKeyNameLength bounds an API key's label.
	MaxAPIKeyNameLength = 64
	// MaxAPIKeyTokenLifetime is the longest validity (exp - iat) accepted for
	// a JWT signed with an API key. The caller signs its own tokens, so this
	// is what keeps a leaked one from working for long.
	MaxAPIKeyTokenLifetime = time.Hour
	// apiKeyClockSkew tolerates clocks of the signing server running slightly
	// ahead of or behind this one.
	apiKeyClockSkew = time.Minute
	// apiKeyLastUsedInterval throttles LastUsedAt updates to one write per
	// key and interval, instead of one per request.
	apiKeyLastUsedInterval = time.Minute
)

// API key errors.
var (
	ErrAPIKeyNotFound      = errors.New("api key not found")
	ErrAPIKeyExists        = errors.New("an api key with this id already exists")
	ErrInvalidAPIKeyName   = fmt.Errorf("api key name must be 1 to %d characters", MaxAPIKeyNameLength)
	ErrInvalidAPIKeyID     = errors.New("api key id must be a UUID")
	ErrInvalidAPIKeyPublic = fmt.Errorf("public key must be a PEM-encoded RSA public key of at least %d bits", MinAPIKeyBits)
)

// apiKeySigningAlgorithms are what an API key may sign with. Neither this
// app's own HS256 tokens nor OIDC access tokens with a non-UUID "kid" are
// taken for one.
var apiKeySigningAlgorithms = []jose.SignatureAlgorithm{jose.RS256}

// CreateAPIKey registers publicKeyPEM for the user under id. id is chosen by
// the caller: for another instance syncing from this one it must be that
// instance's server UUID, which it signs its JWTs' "kid" with.
func (s *Service) CreateAPIKey(ctx context.Context, userID uint, id uuid.UUID, name, publicKeyPEM string) (*domain.APIKey, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxAPIKeyNameLength {
		return nil, ErrInvalidAPIKeyName
	}

	if id == uuid.Nil {
		return nil, ErrInvalidAPIKeyID
	}

	publicKeyPEM = strings.TrimSpace(publicKeyPEM) + "\n"
	if _, err := parseAPIKeyPublicKey(publicKeyPEM); err != nil {
		return nil, err
	}

	user, err := s.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}

	key := &domain.APIKey{ID: id, UserID: user.ID, Name: name, PublicKeyPEM: publicKeyPEM, CreatedAt: time.Now()}

	_, err = s.db.Exec(ctx, `
		INSERT INTO api_keys (id, user_id, name, public_key_pem, created_at) VALUES ($1, $2, $3, $4, $5)`,
		key.ID, key.UserID, key.Name, key.PublicKeyPEM, key.CreatedAt)
	if err != nil {
		if postgres.IsUniqueViolation(err) {
			return nil, ErrAPIKeyExists
		}

		return nil, fmt.Errorf("create api key: %w", err)
	}

	return key, nil
}

// ListAPIKeys returns the user's API keys, newest first.
func (s *Service) ListAPIKeys(ctx context.Context, userID uint) ([]domain.APIKey, error) {
	if _, err := s.GetUser(ctx, userID); err != nil {
		return nil, err
	}

	keys, err := postgres.All[domain.APIKey](ctx, s.db,
		`SELECT `+apiKeyColumns+` FROM api_keys WHERE user_id = $1 ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list api keys of user %d: %w", userID, err)
	}

	return keys, nil
}

// DeleteAPIKey removes the user's API key with keyID and returns it as it
// was. JWTs signed with it stop working right away.
func (s *Service) DeleteAPIKey(ctx context.Context, userID uint, keyID uuid.UUID) (*domain.APIKey, error) {
	key, err := postgres.One[domain.APIKey](ctx, s.db,
		`DELETE FROM api_keys WHERE user_id = $1 AND id = $2 RETURNING `+apiKeyColumns, userID, keyID)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, ErrAPIKeyNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("delete api key %s: %w", keyID, err)
	}

	return &key, nil
}

// userForAPIKey reports whether raw is a JWT signed with an API key (an
// RS256 JWT whose "kid" is a UUID) and, if so, the user the key acts as. Any
// other token is left unhandled.
func (s *Service) userForAPIKey(ctx context.Context, raw string) (user *domain.User, handled bool, err error) {
	parsed, err := jwt.ParseSigned(raw, apiKeySigningAlgorithms)
	if err != nil || len(parsed.Headers) != 1 {
		return nil, false, nil //nolint:nilerr // not an API-key JWT: the other authenticators try it
	}

	keyID, err := uuid.Parse(parsed.Headers[0].KeyID)
	if err != nil {
		return nil, false, nil //nolint:nilerr // not an API-key JWT: the other authenticators try it
	}

	type keyUser struct {
		PublicKeyPEM string `db:"public_key_pem"`
		domain.User
	}

	key, err := postgres.One[keyUser](ctx, s.db, `
		SELECT k.public_key_pem, `+userColumnsOf+`
		FROM api_keys k JOIN users u ON u.id = k.user_id
		WHERE k.id = $1`, keyID)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, true, ErrInvalidSession
	}

	if err != nil {
		return nil, true, err
	}

	pub, err := parseAPIKeyPublicKey(key.PublicKeyPEM)
	if err != nil {
		return nil, true, err
	}

	var claims jwt.Claims
	if err := parsed.Claims(pub, &claims); err != nil {
		slog.Debug("api key token rejected", "key", keyID, "err", err)
		return nil, true, ErrInvalidSession
	}

	if claims.IssuedAt == nil || claims.Expiry == nil ||
		claims.Expiry.Time().Sub(claims.IssuedAt.Time()) > MaxAPIKeyTokenLifetime {
		return nil, true, ErrInvalidSession
	}

	if err := claims.ValidateWithLeeway(jwt.Expected{Time: time.Now()}, apiKeyClockSkew); err != nil {
		return nil, true, ErrInvalidSession
	}

	_, err = s.db.Exec(ctx, `
		UPDATE api_keys SET last_used_at = now()
		WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < $2)`,
		keyID, time.Now().Add(-apiKeyLastUsedInterval))
	if err != nil {
		slog.Warn("record api key use", "key", keyID, "err", err)
	}

	return &key.User, true, nil
}

// parseAPIKeyPublicKey parses a PEM-encoded PKIX RSA public key of at least
// MinAPIKeyBits.
func parseAPIKeyPublicKey(pemStr string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, ErrInvalidAPIKeyPublic
	}

	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, ErrInvalidAPIKeyPublic
	}

	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok || rsaPub.N.BitLen() < MinAPIKeyBits {
		return nil, ErrInvalidAPIKeyPublic
	}

	return rsaPub, nil
}

// SignAPIKeyToken returns a JWT signed with key that authenticates as the API
// key registered under keyID, valid for ttl (at most MaxAPIKeyTokenLifetime).
// internal/infrastructure/remotesync signs its requests to other instances
// with it.
func SignAPIKeyToken(key *rsa.PrivateKey, keyID uuid.UUID, ttl time.Duration) (string, error) {
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader(jose.HeaderKey("kid"), keyID.String()),
	)
	if err != nil {
		return "", fmt.Errorf("create api key signer: %w", err)
	}

	now := time.Now()

	token, err := jwt.Signed(signer).Claims(jwt.Claims{
		IssuedAt: jwt.NewNumericDate(now),
		Expiry:   jwt.NewNumericDate(now.Add(ttl)),
	}).Serialize()
	if err != nil {
		return "", fmt.Errorf("sign api key token: %w", err)
	}

	return token, nil
}
