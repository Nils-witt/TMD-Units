package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-units/internal/domain"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// accessTokenCacheTTL bounds how long a verified access token's resolved
// account is reused without verifying the token again and re-syncing the
// account's groups. A token's own expiry caps it further.
const accessTokenCacheTTL = time.Minute

// accessTokenCachePruneSize is the cache size above which inserting a new
// entry first sweeps out expired ones, keeping the cache from growing
// without bound under a steady stream of distinct tokens.
const accessTokenCachePruneSize = 1024

// accessTokenAlgorithms are the signature algorithms an OIDC provider may
// sign access tokens with. HS256, which this app's own tokens use, is not
// among them, so those never reach an OIDC verifier.
var accessTokenAlgorithms = []jose.SignatureAlgorithm{
	jose.RS256, jose.RS384, jose.RS512,
	jose.PS256, jose.PS384, jose.PS512,
	jose.ES256, jose.ES384, jose.ES512,
	jose.EdDSA,
}

// OIDCAccessTokens authenticates API requests that present a JWT access
// token issued by a trusted OIDC provider directly as their bearer token,
// instead of first exchanging it for a session via the browser sign-in.
// tmd-kit oidcauth checks the issuer, signature (against the issuer's JWKS),
// expiry and audience. A nil *OIDCAccessTokens is valid and never handles
// any token, meaning direct access-token authentication is disabled.
type OIDCAccessTokens struct {
	verifier *oidcauth.Verifier
	// issuers decides which tokens take this path at all (see handles);
	// the verifier checks the issuer again, against the signature.
	issuers     map[string]bool
	groupsClaim string
	adminGroup  string

	mu    sync.Mutex
	cache map[[sha256.Size]byte]cachedAccessToken
}

type cachedAccessToken struct {
	userID  uint
	expires time.Time
}

// NewOIDCAccessTokens returns an authenticator for access tokens issued by
// the SSO provider (cfg.IssuerURL, if set) or any of cfg.AccessTokenIssuers,
// and issued for cfg.AccessTokenAudience. Every issuer is discovered via its
// /.well-known/openid-configuration document. It returns nil (and nil error)
// if no audience is set, meaning direct access-token authentication isn't
// enabled; an audience without any issuer to trust, or issuers without an
// audience, is a configuration error.
func NewOIDCAccessTokens(ctx context.Context, cfg OIDCConfig) (*OIDCAccessTokens, error) {
	if cfg.AccessTokenAudience == "" {
		if len(cfg.AccessTokenIssuers) > 0 {
			return nil, errors.New("OIDC_ACCESS_TOKEN_ISSUERS requires OIDC_ACCESS_TOKEN_AUDIENCE to be set")
		}

		return nil, nil
	}

	// oidcauth refuses an issuer given twice, which used to be harmless here.
	var issuers []string
	for _, iss := range append([]string{cfg.IssuerURL}, cfg.AccessTokenIssuers...) {
		if iss != "" && !slices.Contains(issuers, iss) {
			issuers = append(issuers, iss)
		}
	}

	if len(issuers) == 0 {
		return nil, errors.New("OIDC_ACCESS_TOKEN_AUDIENCE requires an issuer to trust: configure SSO (OIDC_ISSUER_URL, ...) or set OIDC_ACCESS_TOKEN_ISSUERS")
	}

	verifier, err := oidcauth.New(ctx, oidcauth.Options{
		Issuer:         issuers[0],
		Audience:       cfg.AccessTokenAudience,
		GroupsClaim:    cfg.GroupsClaim,
		TrustedIssuers: issuers[1:],
	})
	if err != nil {
		return nil, fmt.Errorf("init oidc access tokens: %w", err)
	}

	trusted := make(map[string]bool, len(issuers))
	for _, iss := range issuers {
		trusted[iss] = true
	}

	return &OIDCAccessTokens{
		verifier:    verifier,
		issuers:     trusted,
		groupsClaim: cfg.GroupsClaim,
		adminGroup:  cfg.AdminGroup,
		cache:       make(map[[sha256.Size]byte]cachedAccessToken),
	}, nil
}

// SetOIDCAccessTokens makes UserForToken also accept access tokens verified
// by a, which may be nil to accept only this app's own tokens.
func (s *Service) SetOIDCAccessTokens(a *OIDCAccessTokens) { s.accessTokens = a }

// userForAccessToken reports whether raw is a token from one of the trusted
// OIDC issuers (handled) and, if so, the account it authenticates as,
// provisioning one on first use. A token from any other issuer — this app's
// own tokens, or anything that isn't a JWT at all — is left unhandled for
// the session lookup. err is non-nil only for a handled token that failed
// verification or account resolution.
func (s *Service) userForAccessToken(ctx context.Context, raw string) (user *domain.User, handled bool, err error) {
	a := s.accessTokens
	if a == nil {
		return nil, false, nil
	}

	if !a.handles(raw) {
		return nil, false, nil
	}

	key := sha256.Sum256([]byte(raw))
	if userID, ok := a.cached(key); ok {
		// Loaded every time, so a deleted account or changed role applies
		// right away rather than when the cache entry expires.
		cached, err := postgres.One[domain.User](ctx, s.db, `SELECT `+userColumns+` FROM users WHERE id = $1`, userID)
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, true, ErrInvalidSession
		}

		if err != nil {
			return nil, true, err
		}

		return &cached, true, nil
	}

	id, expiry, hasGroups, err := a.verify(ctx, raw)
	if err != nil {
		slog.Debug("oidc access token rejected", "err", err)
		return nil, true, ErrInvalidSession
	}

	user, err = s.userForOIDCIdentity(ctx, id)
	if err != nil {
		return nil, true, err
	}
	// Many providers only put groups into the ID token; an access token
	// without the claim leaves the account's groups alone instead of
	// wiping them.
	if hasGroups {
		if err := s.syncOIDCGroups(ctx, user, id); err != nil {
			return nil, true, err
		}
	}

	a.store(key, user.ID, expiry)

	return user, true, nil
}

// verify checks raw with the oidcauth verifier and that it isn't an ID
// token. It returns the identity the token asserts, its expiry, and whether
// it carries the groups claim.
func (a *OIDCAccessTokens) verify(ctx context.Context, raw string) (OIDCIdentity, time.Time, bool, error) {
	p, err := a.verifier.Verify(ctx, raw)
	if err != nil {
		return OIDCIdentity{}, time.Time{}, false, fmt.Errorf("verify oidc access token: %w", err)
	}

	// An ID token isn't a bearer credential for an API, even if its
	// audience happens to match (e.g. when the accepted audience is the
	// client id); rule out the ones that say what they are: Keycloak's
	// "typ" claim, or a nonce, which only ID tokens carry.
	if typ, _ := p.Claims["typ"].(string); typ == "ID" || p.Claims["nonce"] != nil {
		return OIDCIdentity{}, time.Time{}, false, errors.New("id tokens are not accepted as access tokens")
	}

	id := OIDCIdentity{
		Issuer:            p.Issuer,
		Subject:           p.Subject,
		PreferredUsername: p.Username,
		Email:             p.Email,
		Groups:            []string{},
	}

	// The claim is read again rather than taken from p.Groups, so a string
	// claim stays one group and a malformed one is still refused, as for
	// the ID tokens of the SSO sign-in.
	claim, hasGroups := p.Claims[a.groupsClaim]
	if hasGroups {
		rawGroups, err := json.Marshal(claim)
		if err != nil {
			return OIDCIdentity{}, time.Time{}, false, fmt.Errorf("encode groups claim: %w", err)
		}

		if id.Groups, err = parseGroups(rawGroups); err != nil {
			return OIDCIdentity{}, time.Time{}, false, err
		}

		if a.adminGroup != "" {
			isAdmin := slices.Contains(id.Groups, a.adminGroup)
			id.IsAdmin = &isAdmin
		}
	}

	return id, p.ExpiresAt, hasGroups, nil
}

// handles reports whether raw is a JWT signed with a provider's algorithm
// whose (not yet verified) iss claim names a trusted issuer. It only decides
// which verification path a token takes: this app's own HS256 tokens and
// anything that isn't a JWT go to the session lookup.
func (a *OIDCAccessTokens) handles(raw string) bool {
	parsed, err := jwt.ParseSigned(raw, accessTokenAlgorithms)
	if err != nil {
		return false
	}

	var claims jwt.Claims
	if err := parsed.UnsafeClaimsWithoutVerification(&claims); err != nil {
		return false
	}

	return a.issuers[claims.Issuer]
}

func (a *OIDCAccessTokens) cached(key [sha256.Size]byte) (uint, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	e, ok := a.cache[key]
	if !ok || time.Now().After(e.expires) {
		return 0, false
	}

	return e.userID, true
}

func (a *OIDCAccessTokens) store(key [sha256.Size]byte, userID uint, tokenExpiry time.Time) {
	expires := time.Now().Add(accessTokenCacheTTL)
	if tokenExpiry.Before(expires) {
		expires = tokenExpiry
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if len(a.cache) >= accessTokenCachePruneSize {
		now := time.Now()
		for k, e := range a.cache {
			if now.After(e.expires) {
				delete(a.cache, k)
			}
		}
	}

	a.cache[key] = cachedAccessToken{userID: userID, expires: expires}
}
