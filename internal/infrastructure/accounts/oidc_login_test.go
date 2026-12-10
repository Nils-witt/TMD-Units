package accounts

import (
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc/oidctest"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
)

func TestProvisionedUsername(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", MaxUsernameLength+10)

	tests := []struct {
		name string
		id   oidc.Identity
		want string
	}{
		{"preferred username", oidc.Identity{PreferredUsername: "jane", Email: testEmail, Subject: "s1"}, "jane"},
		{"falls back to email", oidc.Identity{PreferredUsername: "  ", Email: testEmail, Subject: "s1"}, testEmail},
		{"falls back to subject", oidc.Identity{Subject: "s1"}, "s1"},
		{"skips a too long claim", oidc.Identity{PreferredUsername: long, Email: testEmail}, testEmail},
		{"truncates a too long subject", oidc.Identity{Subject: long}, long[:MaxUsernameLength]},
	}
	for _, tc := range tests {
		if got := provisionedUsername(tc.id); got != tc.want {
			t.Errorf("%s: provisionedUsername() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestAccessTokenNotHandled(t *testing.T) {
	t.Parallel()

	a, _, mint := oidctest.NewAccessTokens(t, "", false)

	signer, err := newTokenSigner([]byte(strings.Repeat("k", MinJWTSecretLength)))
	if err != nil {
		t.Fatal(err)
	}

	own, err := signer.sign("session", 1, time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	for name, raw := range map[string]string{
		"own session token": own,
		"untrusted issuer":  mint(map[string]any{"iss": "https://evil.example"}),
		"not a jwt":         "opaque-token",
	} {
		if a.Handles(raw) {
			t.Errorf("%s: handled", name)
		}
	}

	// A disabled authenticator handles nothing.
	s := &Service{}
	if _, _, handled, _ := s.userForAccessToken(t.Context(), mint(nil)); handled {
		t.Error("handled without access tokens enabled")
	}
}

// TestUserForAccessToken needs a scratch PostgreSQL database in
// TEST_DATABASE_URL (see TestSyncOIDCGroups).
func TestUserForAccessToken(t *testing.T) {
	t.Parallel()

	db := postgrestest.Open(t)

	s, err := NewService(db, []byte(strings.Repeat("k", MinJWTSecretLength)))
	if err != nil {
		t.Fatal(err)
	}

	a, _, mint := oidctest.NewAccessTokens(t, "", false)
	s.SetOIDCAccessTokens(a, nil)

	ctx := t.Context()

	subject := "sub-" + rand.Text()
	group := "grp-" + rand.Text()[:8]
	withGroups := mint(map[string]any{claimSub: subject, "preferred_username": subject, claimGroups: []string{group}})

	user, err := s.UserForToken(ctx, withGroups)
	if err != nil {
		t.Fatal(err)
	}

	if user.OIDCSubject == nil || *user.OIDCSubject != subject || user.IsAdmin {
		t.Fatalf("provisioned %+v", user)
	}

	// A token without the groups claim resolves to the same account and
	// leaves its groups alone.
	withoutGroups := mint(map[string]any{claimSub: subject, claimExp: time.Now().Add(2 * time.Minute).Unix()})

	again, err := s.UserForToken(ctx, withoutGroups)
	if err != nil {
		t.Fatal(err)
	}

	if again.ID != user.ID {
		t.Fatalf("second token resolved to user %d, want %d", again.ID, user.ID)
	}

	loaded, err := s.GetUser(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}

	if len(loaded.Groups) != 1 || loaded.Groups[0].Name != group {
		t.Fatalf("groups = %+v, want [%s]", loaded.Groups, group)
	}

	// A deleted account stops working even while its token is cached.
	if _, err := s.DeleteUser(ctx, user.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := s.UserForToken(ctx, withGroups); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("deleted user: err = %v, want ErrInvalidSession", err)
	}

	if _, err := db.Exec(t.Context(), `DELETE FROM groups WHERE name = $1`, group); err != nil {
		t.Fatal(err)
	}
}
