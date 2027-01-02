package oidc_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc/oidctest"
)

func TestAccessTokenVerify(t *testing.T) {
	t.Parallel()

	a, issuer, mint := oidctest.NewAccessTokens(t, groupAdmins, false)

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
		{"id token", map[string]any{"scope": nil, "azp": nil}, true, nil, nil},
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

func TestAccessTokenVerifyReadOnly(t *testing.T) {
	t.Parallel()

	a, _, mint := oidctest.NewAccessTokens(t, "", true)

	raw := mint(map[string]any{"sid": "s-1"})
	if !a.Handles(raw) {
		t.Fatal("token from read-only issuer not handled")
	}

	id, _, _, err := a.Verify(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}

	if !id.ReadOnly || id.SID != "s-1" || id.IssuedAt.IsZero() {
		t.Errorf("identity = %+v, want read-only with sid s-1 and an issue time", id)
	}
}

func TestNilAccessTokensHandlesNothing(t *testing.T) {
	t.Parallel()

	var a *oidc.AccessTokens

	_, _, mint := oidctest.NewAccessTokens(t, "", false)
	if a.Handles(mint(nil)) || a.ManagesAdminRole() {
		t.Error("nil AccessTokens handles a token or manages the admin role")
	}
}

//go:fix inline

func deref(b *bool) any {
	if b == nil {
		return nil
	}

	return *b
}
