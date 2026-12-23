package accounts

import (
	"testing"
	"time"

	"nilswitt.dev/tmd-kit/tokens/apitoken"

	"nilswitt.dev/tmd-units/internal/infrastructure/oidc/oidctest"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
)

// The accounts of a read-only cache are the cloud's: signing in there must
// work without changing them, or the next change from the cloud collides.
func TestReadOnly_SignsInWithoutWriting(t *testing.T) {
	t.Parallel()

	db := postgrestest.OpenOwn(t, "units_readonly")
	a, _, mint := oidctest.NewAccessTokens(t, "admins", false)
	s := NewService(db, apitoken.New(db, TokenService, nil))
	s.SetOIDCAccessTokens(a, nil)

	known := mint(map[string]any{"sub": "known", "preferred_username": "anna", "groups": []string{"crew"}})
	if _, err := s.Authenticate(t.Context(), known); err != nil {
		t.Fatal(err)
	}

	count := func() (n int) {
		t.Helper()

		if err := db.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM users) * 100 + (SELECT count(*) FROM groups) * 10
			+ (SELECT count(*) FROM user_groups) + (SELECT count(*) FROM users WHERE is_admin) * 1000`).Scan(&n); err != nil {
			t.Fatal(err)
		}

		return n
	}
	before := count()

	s.SetReadOnly(true)

	c, err := s.Authenticate(t.Context(), mint(map[string]any{"sub": "known", "groups": []string{"admins", "new"}}))
	if err != nil || c.User.ID == 0 || c.User.Username != "anna" || !c.User.IsAdmin {
		t.Errorf("a known user: %+v, %v", c.User, err)
	}

	c, err = s.Authenticate(t.Context(), mint(map[string]any{"sub": "new", "preferred_username": "ben"}))
	if err != nil || c.User.ID != 0 || c.User.Username != "ben" || c.User.IsAdmin {
		t.Errorf("a new user: %+v, %v", c.User, err)
	}

	raw, _, err := s.ReplaceServiceToken(t.Context(), "api", "host", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	if c, err = s.Authenticate(t.Context(), raw); err != nil || c.User.Username != "service:api" {
		t.Errorf("the token of the own stack's api: %+v, %v", c.User, err)
	}

	if after := count(); after != before {
		t.Errorf("signing in changed the accounts: %d, was %d", after, before)
	}
}
