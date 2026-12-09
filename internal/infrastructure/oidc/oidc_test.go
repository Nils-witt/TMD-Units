package oidc_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc/oidctest"
)

func TestExchangeSyncsGroups(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		adminGroup string
		idToken    map[string]any
		// userinfo nil means the provider has no userinfo endpoint.
		userinfo   map[string]any
		wantGroups []string
		wantAdmin  *bool
	}{
		{"admin sync off", "", map[string]any{claimGroups: []string{groupAdmins}}, nil, []string{groupAdmins}, nil},
		{"member via id token", groupAdmins, map[string]any{claimGroups: []string{groupStaff, groupAdmins}}, nil, []string{groupAdmins, groupStaff}, new(true)},
		{"not a member", groupAdmins, map[string]any{claimGroups: []string{groupStaff}}, nil, []string{groupStaff}, new(false)},
		{"single group string", groupAdmins, map[string]any{claimGroups: groupAdmins}, nil, []string{groupAdmins}, new(true)},
		{"member via userinfo", groupAdmins, nil, map[string]any{claimGroups: []string{groupAdmins}}, []string{groupAdmins}, new(true)},
		{"id token wins over userinfo", groupAdmins, map[string]any{claimGroups: []string{}}, map[string]any{claimGroups: []string{groupAdmins}}, []string{}, new(false)},
		{"claim missing everywhere", groupAdmins, nil, map[string]any{}, []string{}, new(false)},
		{"no userinfo endpoint", "", nil, nil, []string{}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			op := oidctest.NewOP(t, tc.idToken, tc.userinfo)

			p, err := oidc.NewProvider(t.Context(), oidc.Config{
				IssuerURL:   op.URL,
				ClientID:    "client",
				RedirectURL: "http://app.example" + oidc.CallbackPath,
				AdminGroup:  tc.adminGroup,
				GroupsClaim: claimGroups,
			})
			if err != nil {
				t.Fatal(err)
			}

			flow := oidc.Flow{State: "state", Nonce: oidctest.Nonce, Verifier: "verifier"}

			id, err := p.Exchange(t.Context(), flow, "state", "code")
			if err != nil {
				t.Fatal(err)
			}

			if id.Subject != oidctest.Subject {
				t.Errorf("subject = %q", id.Subject)
			}

			if !slices.Equal(id.Groups, tc.wantGroups) || id.Groups == nil {
				t.Errorf("Groups = %#v, want %q", id.Groups, tc.wantGroups)
			}

			if (id.IsAdmin == nil) != (tc.wantAdmin == nil) || (id.IsAdmin != nil && *id.IsAdmin != *tc.wantAdmin) {
				t.Errorf("IsAdmin = %v, want %v", deref(id.IsAdmin), deref(tc.wantAdmin))
			}
		})
	}
}

func TestAccessTokenVerify(t *testing.T) {
	t.Parallel()

	a, issuer, mint := oidctest.NewAccessTokens(t, groupAdmins)

	tests := []struct {
		name       string
		claims     map[string]any
		wantErr    bool
		wantGroups []string
		wantAdmin  *bool
	}{
		{"valid", map[string]any{"preferred_username": "jane"}, false, nil, nil},
		{"among several audiences", map[string]any{claimAud: []string{"x", testAud}}, false, nil, nil},
		{"group as a string", map[string]any{claimGroups: "staff team"}, false, []string{"staff team"}, new(false)},
		{"groups and admin role", map[string]any{claimGroups: []string{groupStaff, groupAdmins}}, false, []string{groupAdmins, groupStaff}, new(true)},
		{"groups without admin group", map[string]any{claimGroups: []string{groupStaff}}, false, []string{groupStaff}, new(false)},
		{"wrong audience", map[string]any{claimAud: "client"}, true, nil, nil},
		{"expired", map[string]any{claimExp: time.Now().Add(-time.Minute).Unix()}, true, nil, nil},
		{"keycloak id token", map[string]any{"typ": "ID"}, true, nil, nil},
		{"id token with nonce", map[string]any{"nonce": "n"}, true, nil, nil},
		{"malformed groups", map[string]any{claimGroups: 42}, true, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			raw := mint(tc.claims)

			if !a.Handles(raw) {
				t.Fatal("token from trusted issuer not handled")
			}

			id, expiry, hasGroups, err := a.Verify(t.Context(), raw)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %t", err, tc.wantErr)
			}

			if err != nil {
				return
			}

			if id.Issuer != issuer || id.Subject != oidctest.Subject || expiry.IsZero() {
				t.Errorf("identity = %+v, expiry %s", id, expiry)
			}

			if hasGroups != (tc.wantGroups != nil) || (hasGroups && !slices.Equal(id.Groups, tc.wantGroups)) {
				t.Errorf("groups = %q (claim present %t), want %q", id.Groups, hasGroups, tc.wantGroups)
			}

			if (id.IsAdmin == nil) != (tc.wantAdmin == nil) || (id.IsAdmin != nil && *id.IsAdmin != *tc.wantAdmin) {
				t.Errorf("IsAdmin = %v, want %v", deref(id.IsAdmin), deref(tc.wantAdmin))
			}
		})
	}

	t.Run("bad signature", func(t *testing.T) {
		t.Parallel()

		raw := mint(nil)

		raw = raw[:len(raw)-4] + strings.Repeat("A", 4)
		if _, _, _, err := a.Verify(t.Context(), raw); err == nil {
			t.Fatal("tampered token verified")
		}
	})
}

func TestNewOIDCAccessTokensConfig(t *testing.T) {
	t.Parallel()

	a, err := oidc.NewAccessTokens(t.Context(), oidc.Config{})
	if a != nil || err != nil {
		t.Errorf("no audience: %v, %v; want disabled", a, err)
	}

	if _, err := oidc.NewAccessTokens(t.Context(), oidc.Config{AccessTokenIssuers: []string{"https://idp.example"}}); err == nil {
		t.Error("issuers without audience accepted")
	}

	if _, err := oidc.NewAccessTokens(t.Context(), oidc.Config{AccessTokenAudience: testAud}); err == nil {
		t.Error("audience without issuer accepted")
	}

	// The SSO issuer listed again among the extra issuers is trusted once,
	// not refused as a duplicate.
	op, _ := oidctest.NewSigningOP(t, nil, nil)
	if _, err := oidc.NewAccessTokens(t.Context(), oidc.Config{IssuerURL: op.URL, AccessTokenAudience: testAud, AccessTokenIssuers: []string{op.URL}}); err != nil {
		t.Errorf("repeated issuer: %v", err)
	}
}

//go:fix inline

func deref(b *bool) any {
	if b == nil {
		return nil
	}

	return *b
}
