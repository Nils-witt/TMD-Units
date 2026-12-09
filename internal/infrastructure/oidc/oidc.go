// Package oidc talks to OpenID Connect providers: the SSO sign-in's
// authorization code flow, and the verification of access tokens API
// clients present as bearer tokens.
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// CallbackPath is where the provider sends the browser back after
// sign-in; OIDC_REDIRECT_URL must point here.
const CallbackPath = "/api/auth/oidc/callback"

// Config configures the optional OpenID Connect (SSO) login.
type Config struct {
	IssuerURL    string `env:"OIDC_ISSUER_URL"`
	ClientID     string `env:"OIDC_CLIENT_ID"`
	ClientSecret string `env:"OIDC_CLIENT_SECRET"`
	RedirectURL  string `env:"OIDC_REDIRECT_URL"`
	// ExtraScopes are requested in addition to openid, profile and email,
	// e.g. "groups" for providers that only send groups when asked.
	ExtraScopes []string `env:"OIDC_EXTRA_SCOPES" envSeparator:" "`
	// AdminGroup, when set, makes the provider the source of truth for the
	// administrator role of SSO accounts: on every sign-in, the account is
	// an administrator exactly if GroupsClaim lists this group.
	AdminGroup string `env:"OIDC_ADMIN_GROUP"`
	// GroupsClaim names the claim listing the user's groups, which are
	// copied to the account on every sign-in.
	GroupsClaim string `env:"OIDC_GROUPS_CLAIM" envDefault:"groups"`

	// AccessTokenAudience, if set, lets API clients present a JWT access
	// token directly as their bearer token, provided its aud claim contains
	// this value. Tokens are accepted from the login provider above (if
	// configured) and from AccessTokenIssuers (see NewAccessTokens).
	AccessTokenAudience string `env:"OIDC_ACCESS_TOKEN_AUDIENCE"`
	// AccessTokenIssuers are additional issuers whose access tokens are
	// trusted alongside the login provider's. They don't need login to be
	// configured at all.
	AccessTokenIssuers []string `env:"OIDC_ACCESS_TOKEN_ISSUERS" envSeparator:","`
}

// Provider runs the authorization code flow (with PKCE) against one
// provider. A nil *Provider means SSO is not configured.
type Provider struct {
	issuer      string
	provider    *gooidc.Provider
	verifier    *gooidc.IDTokenVerifier
	oauth2      oauth2.Config
	adminGroup  string
	groupsClaim string
}

// NewProvider discovers the provider via its
// /.well-known/openid-configuration document.
func NewProvider(ctx context.Context, cfg Config) (*Provider, error) {
	provider, err := gooidc.NewProvider(ctx, cfg.IssuerURL)
	if err != nil {
		return nil, fmt.Errorf("discover oidc provider %q: %w", cfg.IssuerURL, err)
	}

	return &Provider{
		issuer:      cfg.IssuerURL,
		provider:    provider,
		adminGroup:  cfg.AdminGroup,
		groupsClaim: cfg.GroupsClaim,
		verifier:    provider.Verifier(&gooidc.Config{ClientID: cfg.ClientID}),
		oauth2: oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.RedirectURL,
			Endpoint:     provider.Endpoint(),
			Scopes:       append([]string{gooidc.ScopeOpenID, "profile", "email"}, cfg.ExtraScopes...),
		},
	}, nil
}

// ManagesAdminRole reports whether group sync decides the administrator role
// of SSO accounts, so it must not be changed by hand.
func (p *Provider) ManagesAdminRole() bool { return p != nil && p.adminGroup != "" }

// Flow is the per-attempt secret state that the browser carries (in a
// short-lived cookie) from the start of a sign-in to the callback: State
// protects against CSRF, Nonce against replayed ID tokens, and Verifier is
// the PKCE code verifier.
type Flow struct {
	State    string
	Nonce    string
	Verifier string
}

// NewFlow returns a sign-in flow with fresh random state, nonce and PKCE
// verifier.
func NewFlow() (Flow, error) {
	state, err := randomValue()
	if err != nil {
		return Flow{}, err
	}

	nonce, err := randomValue()
	if err != nil {
		return Flow{}, err
	}

	return Flow{State: state, Nonce: nonce, Verifier: oauth2.GenerateVerifier()}, nil
}

// AuthCodeURL is where the browser is sent to sign in at the provider.
func (p *Provider) AuthCodeURL(flow Flow) string {
	return p.oauth2.AuthCodeURL(flow.State, gooidc.Nonce(flow.Nonce), oauth2.S256ChallengeOption(flow.Verifier))
}

// Identity is a verified identity from the provider's ID token.
type Identity struct {
	Issuer            string
	Subject           string
	PreferredUsername string
	Email             string
	// Groups are the user's groups at the provider, sorted and without
	// duplicates; empty when the provider sends none.
	Groups []string
	// IsAdmin is the administrator role granted by the provider's groups,
	// or nil when group sync is off and the role is managed in the app.
	IsAdmin *bool
}

// Exchange trades the callback's authorization code for an ID token and
// verifies it (signature, audience, expiry and nonce).
func (p *Provider) Exchange(ctx context.Context, flow Flow, state, code string) (Identity, error) {
	if flow.State == "" || subtle.ConstantTimeCompare([]byte(state), []byte(flow.State)) != 1 {
		return Identity{}, errors.New("state mismatch")
	}

	token, err := p.oauth2.Exchange(ctx, code, oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		return Identity{}, fmt.Errorf("exchange authorization code: %w", err)
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return Identity{}, errors.New("token response has no id_token")
	}

	idToken, err := p.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return Identity{}, fmt.Errorf("verify id token: %w", err)
	}

	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(flow.Nonce)) != 1 {
		return Identity{}, errors.New("nonce mismatch")
	}

	var claims struct {
		PreferredUsername string `json:"preferred_username"`
		Email             string `json:"email"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return Identity{}, fmt.Errorf("decode id token claims: %w", err)
	}

	identity := Identity{
		Issuer:            idToken.Issuer,
		Subject:           idToken.Subject,
		PreferredUsername: claims.PreferredUsername,
		Email:             claims.Email,
	}

	groups, err := p.groups(ctx, idToken, token)
	if err != nil {
		return Identity{}, err
	}

	identity.Groups = groups
	if p.ManagesAdminRole() {
		isAdmin := slices.Contains(groups, p.adminGroup)
		identity.IsAdmin = &isAdmin
	}

	return identity, nil
}

// groups reads the groups claim from the ID token or, since many providers
// leave it out of the ID token by default, from the userinfo endpoint. A
// user without the claim, or at a provider without userinfo, is in no groups.
func (p *Provider) groups(ctx context.Context, idToken *gooidc.IDToken, token *oauth2.Token) ([]string, error) {
	var claims map[string]json.RawMessage
	if err := idToken.Claims(&claims); err != nil {
		return nil, fmt.Errorf("decode id token claims: %w", err)
	}

	if raw, ok := claims[p.groupsClaim]; ok {
		return parseGroups(raw)
	}

	return p.userInfoGroups(ctx, idToken.Subject, token)
}

// userInfoGroups reads the groups claim from the userinfo endpoint.
func (p *Provider) userInfoGroups(ctx context.Context, subject string, token *oauth2.Token) ([]string, error) {
	if p.provider.UserInfoEndpoint() == "" {
		return []string{}, nil
	}

	info, err := p.provider.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil {
		return nil, fmt.Errorf("fetch userinfo: %w", err)
	}

	var claims map[string]json.RawMessage
	if err := info.Claims(&claims); err != nil {
		return nil, fmt.Errorf("decode userinfo claims: %w", err)
	}

	raw, ok := claims[p.groupsClaim]
	if !ok {
		// Only a problem when roles depend on groups; otherwise the
		// provider may simply not be set up to send them.
		if p.ManagesAdminRole() {
			slog.Warn("oidc groups claim missing from id token and userinfo", "claim", p.groupsClaim, "subject", subject)
		}

		return []string{}, nil
	}

	return parseGroups(raw)
}

// parseGroups accepts a list of group names or, as some providers send for
// a single group, one string.
func parseGroups(raw json.RawMessage) ([]string, error) {
	var groups []string
	if err := json.Unmarshal(raw, &groups); err != nil {
		var group string
		if err := json.Unmarshal(raw, &group); err != nil {
			return nil, fmt.Errorf("groups claim is neither a string nor a list of strings: %s", raw)
		}

		groups = []string{group}
	}
	// A JSON null decodes to a nil slice.
	groups = slices.DeleteFunc(groups, func(g string) bool { return g == "" })
	slices.Sort(groups)

	return append([]string{}, slices.Compact(groups)...), nil
}

func randomValue() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate random value: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(b), nil
}
