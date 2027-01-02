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

	"nilswitt.dev/tmd-kit/oidcauth"

	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
)

// The fake provider's fixed values.
const (
	// Subject is the subject of the tokens it issues by default.
	Subject = "sub-1"
	// Audience is the audience NewAccessTokens accepts.
	Audience = "api"
	// GroupsClaim is the claim NewAccessTokens reads groups from.
	GroupsClaim = "groups"
)

// NewSigningOP serves just enough of an OpenID provider for tmd-kit
// oidcauth (discovery and keys) and returns a function signing arbitrary
// claims with the provider's key, e.g. to mint access tokens.
func NewSigningOP(t *testing.T) (*httptest.Server, func(claims map[string]any) string) {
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
		writeJSON(w, map[string]any{
			"issuer":                                srv.URL,
			"authorization_endpoint":                srv.URL + "/auth",
			"token_endpoint":                        srv.URL + "/token",
			"jwks_uri":                              srv.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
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

	return srv, sign
}

// NewAccessTokens returns an authenticator trusting a fake provider for
// "api", and a function minting access tokens from it: issued for "api" and
// expiring in a minute unless claims say otherwise. With readOnly the
// provider is a read-only issuer.
func NewAccessTokens(t *testing.T, adminGroup string, readOnly bool) (*oidc.AccessTokens, string, func(claims map[string]any) string) {
	t.Helper()
	op, sign := NewSigningOP(t)
	// oidcauth needs a full issuer; a read-only one is added next to it.
	issuer, opts := op.URL, oidcauth.Options{Issuer: op.URL, Audience: Audience, GroupsClaim: GroupsClaim}

	if readOnly {
		full, _ := NewSigningOP(t)
		opts.Issuer, opts.ReadOnlyIssuers = full.URL, []string{op.URL}
	}

	verifier, err := oidcauth.New(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}

	a := oidc.NewAccessTokens(verifier, []string{issuer}, GroupsClaim, adminGroup)

	mint := func(claims map[string]any) string {
		all := map[string]any{
			"iss": issuer, "sub": Subject, "aud": Audience, "azp": Audience, "scope": "openid",
			"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		}
		maps.Copy(all, claims)

		return sign(all)
	}

	return a, issuer, mint
}
