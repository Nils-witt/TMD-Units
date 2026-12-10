package oidc

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"nilswitt.dev/tmd-kit/oidcauth"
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

// AccessTokens verifies the access tokens of the trusted OIDC providers
// that API requests present as their bearer token; resolving them to
// accounts is the caller's. tmd-kit oidcauth checks the issuer, signature
// (against the issuer's JWKS), expiry and audience. A nil *AccessTokens
// handles no token.
type AccessTokens struct {
	verifier Verifier
	// issuers decides which tokens take this path at all (see Handles);
	// the verifier checks the issuer again, against the signature.
	issuers     map[string]bool
	groupsClaim string
	adminGroup  string

	mu    sync.Mutex
	cache map[[sha256.Size]byte]Cached
}

// Verifier verifies the providers' access tokens (oidcauth.Verifier).
type Verifier interface {
	Verify(ctx context.Context, rawToken string) (oidcauth.Principal, error)
}

// Cached is what a verified token resolved to, reused for a minute without
// verifying the token again.
type Cached struct {
	UserID uint
	// Identity keeps what a back-channel logout revokes the token by, and
	// whether it may only read.
	Identity Identity
	expires  time.Time
}

// NewAccessTokens accepts the access tokens verifier verifies, from the
// given issuers: every issuer verifier trusts, read-only ones included.
// Groups are read from groupsClaim; membership of adminGroup, unless empty,
// decides the administrator role.
func NewAccessTokens(verifier Verifier, issuers []string, groupsClaim, adminGroup string) *AccessTokens {
	trusted := make(map[string]bool, len(issuers))
	for _, iss := range issuers {
		trusted[iss] = true
	}

	return &AccessTokens{
		verifier:    verifier,
		issuers:     trusted,
		groupsClaim: groupsClaim,
		adminGroup:  adminGroup,
		cache:       make(map[[sha256.Size]byte]Cached),
	}
}

// ManagesAdminRole reports whether the provider's groups decide the
// administrator role, so a change made in the app would be undone.
func (a *AccessTokens) ManagesAdminRole() bool { return a != nil && a.adminGroup != "" }

// Verify checks raw with the verifier and that it isn't an ID token. It
// returns the identity the token asserts, its expiry, and whether it carries
// the groups claim.
func (a *AccessTokens) Verify(ctx context.Context, raw string) (Identity, time.Time, bool, error) {
	p, err := a.verifier.Verify(ctx, raw)
	if err != nil {
		return Identity{}, time.Time{}, false, fmt.Errorf("verify oidc access token: %w", err)
	}

	// An ID token isn't a bearer credential for an API, even if its
	// audience happens to match (e.g. when the accepted audience is the
	// client id); rule out the ones that say what they are: Keycloak's
	// "typ" claim, or a nonce, which only ID tokens carry.
	if typ, _ := p.Claims["typ"].(string); typ == "ID" || p.Claims["nonce"] != nil {
		return Identity{}, time.Time{}, false, errors.New("id tokens are not accepted as access tokens")
	}

	id := Identity{
		Issuer:            p.Issuer,
		Subject:           p.Subject,
		PreferredUsername: p.Username,
		Email:             p.Email,
		Groups:            []string{},
		ReadOnly:          p.ReadOnly,
		SID:               p.SID,
		IssuedAt:          p.IssuedAt,
		ExpiresAt:         p.ExpiresAt,
	}

	// The claim is read again rather than taken from p.Groups, so a string
	// claim stays one group and a malformed one is still refused, as for
	// the ID tokens of the SSO sign-in.
	claim, hasGroups := p.Claims[a.groupsClaim]
	if hasGroups {
		rawGroups, err := json.Marshal(claim)
		if err != nil {
			return Identity{}, time.Time{}, false, fmt.Errorf("encode groups claim: %w", err)
		}

		if id.Groups, err = parseGroups(rawGroups); err != nil {
			return Identity{}, time.Time{}, false, err
		}

		if a.adminGroup != "" {
			isAdmin := slices.Contains(id.Groups, a.adminGroup)
			id.IsAdmin = &isAdmin
		}
	}

	return id, p.ExpiresAt, hasGroups, nil
}

// Handles reports whether raw is a JWT signed with a provider's algorithm
// whose (not yet verified) iss claim names a trusted issuer. It only decides
// which verification path a token takes: this app's own HS256 tokens, its
// RS256 sync keys and anything that isn't a JWT go the other paths.
func (a *AccessTokens) Handles(raw string) bool {
	if a == nil {
		return false
	}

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

// Cached returns what the token with the SHA-256 key was resolved to, if
// that is recent enough to reuse without verifying the token again.
func (a *AccessTokens) Cached(key [sha256.Size]byte) (Cached, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	e, ok := a.cache[key]
	if !ok || time.Now().After(e.expires) {
		return Cached{}, false
	}

	return e, true
}

// Remember caches that the token with the SHA-256 key resolved to the
// account userID with id, until tokenExpiry or for accessTokenCacheTTL,
// whichever is sooner.
func (a *AccessTokens) Remember(key [sha256.Size]byte, userID uint, id Identity, tokenExpiry time.Time) {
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

	a.cache[key] = Cached{UserID: userID, Identity: id, expires: expires}
}
