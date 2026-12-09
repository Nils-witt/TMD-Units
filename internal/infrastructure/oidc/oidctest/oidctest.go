// Package oidctest fakes an OpenID provider for tests.
package oidctest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
)

// The fake provider's fixed values.
const (
	// Nonce is the nonce of the ID tokens the fake provider issues.
	Nonce = "nonce"
	// Subject is the subject of the tokens it issues by default.
	Subject = "sub-1"
	// Audience is the audience NewAccessTokens accepts.
	Audience = "api"
	// GroupsClaim is the claim NewAccessTokens reads groups from.
	GroupsClaim = "groups"
)

// NewOP serves just enough of an OpenID provider for Exchange: discovery,
// keys, a token endpoint issuing an ID token with extraClaims, and, unless
// userinfo is nil, a userinfo endpoint.
func NewOP(t *testing.T, extraClaims, userinfo map[string]any) *httptest.Server {
	t.Helper()
	srv, _ := NewSigningOP(t, extraClaims, userinfo)

	return srv
}

// NewSigningOP is NewOP that also returns a function signing
// arbitrary claims with the provider's key, e.g. to mint access tokens.
func NewSigningOP(t *testing.T, extraClaims, userinfo map[string]any) (*httptest.Server, func(claims map[string]any) string) {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	b64 := base64.RawURLEncoding.EncodeToString
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		doc := map[string]any{
			"issuer":                                srv.URL,
			"authorization_endpoint":                srv.URL + "/auth",
			"token_endpoint":                        srv.URL + "/token",
			"jwks_uri":                              srv.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		}
		if userinfo != nil {
			doc["userinfo_endpoint"] = srv.URL + "/userinfo"
		}

		writeJSON(w, doc)
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"keys": []map[string]any{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
			"n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})

	sign := func(claims map[string]any) string {
		header, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "k1", "typ": "JWT"})
		payload, _ := json.Marshal(claims)
		signed := b64(header) + "." + b64(payload)
		digest := sha256.Sum256([]byte(signed))

		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			t.Error(err)
		}

		return signed + "." + b64(sig)
	}

	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		claims := map[string]any{
			"iss": srv.URL, "sub": Subject, "aud": "client", "nonce": Nonce,
			"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		}
		maps.Copy(claims, extraClaims)
		writeJSON(w, map[string]any{
			"access_token": "access", "token_type": "Bearer", "expires_in": 60,
			"id_token": sign(claims),
		})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, _ *http.Request) {
		info := map[string]any{"sub": Subject}
		maps.Copy(info, userinfo)
		writeJSON(w, info)
	})

	return srv, sign
}

// NewAccessTokens returns an authenticator trusting a fake provider for
// "api", and a function minting access tokens from it: issued for "api" and
// expiring in a minute unless claims say otherwise.
func NewAccessTokens(t *testing.T, adminGroup string) (*oidc.AccessTokens, string, func(claims map[string]any) string) {
	t.Helper()
	op, sign := NewSigningOP(t, nil, nil)

	a, err := oidc.NewAccessTokens(t.Context(), oidc.Config{
		AccessTokenAudience: Audience,
		AccessTokenIssuers:  []string{op.URL},
		GroupsClaim:         GroupsClaim,
		AdminGroup:          adminGroup,
	})
	if err != nil {
		t.Fatal(err)
	}

	mint := func(claims map[string]any) string {
		all := map[string]any{
			"iss": op.URL, "sub": Subject, "aud": Audience,
			"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		}
		maps.Copy(all, claims)

		return sign(all)
	}

	return a, op.URL, mint
}
