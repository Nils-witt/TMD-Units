package accounts

import (
	"crypto/rand"
	"slices"
	"strings"
	"testing"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
)

// TestSyncOIDCGroups needs a scratch PostgreSQL database in
// TEST_DATABASE_URL, e.g. postgres://app:app@localhost:5432/app_test?sslmode=disable.
func TestSyncOIDCGroups(t *testing.T) {
	t.Parallel()

	db := postgrestest.Open(t)

	s, err := NewService(db, []byte(strings.Repeat("k", MinJWTSecretLength)))
	if err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()

	// Unique names keep reruns against the same database independent.
	p := rand.Text()[:8] + "-"
	a, b, c := p+"a", p+"b", p+"c"
	id := oidc.Identity{Issuer: "https://issuer.example", Subject: p + claimSub, PreferredUsername: p + "jane"}

	memberOf := func(want ...string) *domain.User {
		t.Helper()

		user, err := s.userForOIDCIdentity(ctx, id)
		if err != nil {
			t.Fatal(err)
		}

		if err := s.syncOIDCGroups(ctx, user, id); err != nil {
			t.Fatal(err)
		}

		stored, err := s.GetUser(ctx, user.ID)
		if err != nil {
			t.Fatal(err)
		}

		for _, u := range []*domain.User{user, stored} {
			var got []string
			for _, g := range u.Groups {
				got = append(got, g.Name)
			}

			if !slices.Equal(got, want) {
				t.Fatalf("groups = %q, want %q", got, want)
			}
		}

		return stored
	}

	id.Groups = []string{a, b}
	memberOf(a, b)
	id.Groups = []string{b, c}
	memberOf(b, c)

	id.Groups = []string{}

	memberOf()

	// Groups outlive their last member.
	names, err := postgres.Column[string](ctx, db, `SELECT name FROM groups WHERE name = ANY($1) ORDER BY name`, []string{a, b, c})
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(names, []string{a, b, c}) {
		t.Errorf("groups after leaving all = %q", names)
	}

	// The admin role follows the admin group.
	id.Groups, id.IsAdmin = []string{a}, new(true)
	if u := memberOf(a); !u.IsAdmin {
		t.Error("not an administrator after joining the admin group")
	}

	id.IsAdmin = new(false)
	if u := memberOf(a); u.IsAdmin {
		t.Error("still an administrator after leaving the admin group")
	}

	// Memberships go with the user and with the group.
	user := memberOf(a)
	id.Groups = []string{a, b}
	memberOf(a, b)

	if _, err := db.Exec(ctx, `DELETE FROM groups WHERE name = $1`, b); err != nil {
		t.Fatal(err)
	}

	if u, _ := s.GetUser(ctx, user.ID); len(u.Groups) != 1 {
		t.Errorf("groups after deleting %s = %v", b, u.Groups)
	}

	if _, err := s.DeleteUser(ctx, user.ID); err != nil {
		t.Fatal(err)
	}

	var left int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM user_groups WHERE user_id = $1`, user.ID).Scan(&left); err != nil {
		t.Fatal(err)
	}

	if left != 0 {
		t.Errorf("%d memberships left after deleting the user", left)
	}

	groups, err := s.ListGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.ContainsFunc(groups, func(g domain.Group) bool { return g.Name == a && len(g.Users) == 0 }) {
		t.Errorf("ListGroups lacks empty group %s", a)
	}
}
