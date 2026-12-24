package accounts

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-kit/proxyauth"

	"nilswitt.dev/tmd-units/internal/infrastructure/oidc/oidctest"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
)

const claimUsername = "preferred_username"

func TestUserForCertificate(t *testing.T) {
	t.Parallel()

	db := postgrestest.Open(t)
	s := newTestService(db)
	tag := strings.ToLower(rand.Text()[:10])
	jane, twin, service := "jane-"+tag, "twin-"+tag, "service:"+tag

	add := func(username, subject, email string, age time.Duration) (id uint) {
		t.Helper()

		err := db.QueryRow(t.Context(), `INSERT INTO users (username, oidc_subject, oidc_issuer, email, created_at, updated_at)
			VALUES ($1, NULLIF($2, ''), $1, $3, $4, now()) RETURNING id`, username, subject, email, time.Now().Add(-age)).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}

		return id
	}

	janeID := add(jane, "s1-"+tag, jane+"@example.com", time.Hour)
	add("later-"+tag, "s1-"+tag, jane+"@example.com", 0) // Same subject: never signed in to.
	twinID := add(twin, "s2-"+tag, "shared-"+tag, 0)
	add(strings.ToUpper(twin), "s3-"+tag, "SHARED-"+tag, 0)
	add(service, "", "", 0)

	t.Cleanup(func() {
		_, _ = db.Exec(context.WithoutCancel(t.Context()), `DELETE FROM users WHERE lower(username) LIKE '%' || $1`, tag)
	})

	for _, tc := range []struct {
		name  string
		match proxyauth.Match
		cn    string
		want  uint
	}{
		{"username", proxyauth.MatchUsername, jane, janeID},
		{"another case", proxyauth.MatchUsername, strings.ToUpper(jane), janeID},
		{"exact among several", proxyauth.MatchUsername, twin, twinID},
		{"ambiguous", proxyauth.MatchUsername, "Twin-" + tag, 0},
		{"a newer account of the subject", proxyauth.MatchUsername, "later-" + tag, 0},
		{"service account", proxyauth.MatchUsername, service, 0},
		{"unknown", proxyauth.MatchUsername, "nobody-" + tag, 0},
		{"email", proxyauth.MatchEmail, strings.ToUpper(jane) + "@example.com", janeID},
		{"shared email", proxyauth.MatchEmail, "shared-" + tag, 0},
		{"a username is no email", proxyauth.MatchEmail, jane, 0},
		{"empty email", proxyauth.MatchEmail, "", 0},
	} {
		u, err := s.UserForCertificate(t.Context(), tc.match, tc.cn)
		if tc.want == 0 {
			if !errors.Is(err, ErrUnknownCertificateUser) {
				t.Errorf("%s: %+v, %v, want ErrUnknownCertificateUser", tc.name, u, err)
			}

			continue
		}

		if err != nil || u.ID != tc.want {
			t.Errorf("%s: %+v, %v, want account %d", tc.name, u, err, tc.want)
		}
	}
}

// TestSignInsForCertificates checks what access tokens say about certificates:
// the email address, and that a disabled user is let in again; neither by a
// read-only issuer's.
func TestSignInsForCertificates(t *testing.T) {
	t.Parallel()

	db := postgrestest.Open(t)
	subject := "cert-" + strings.ToLower(rand.Text()[:12])
	email := subject + "@example.com"
	disabledAt := time.Now().Add(-time.Minute)

	signIn := func(readOnly bool, address string, issuedAt time.Time) *Service {
		t.Helper()

		s := newTestService(db)
		a, _, mint := oidctest.NewAccessTokens(t, "", readOnly)
		s.SetOIDCAccessTokens(a, nil)

		_, err := s.Authenticate(t.Context(), mint(map[string]any{
			claimSub: subject, claimUsername: subject, "email": address, "iat": issuedAt.Unix(),
		}))
		if err != nil {
			t.Fatal(err)
		}

		return s
	}
	check := func(s *Service, step, address string, isFound bool) {
		t.Helper()

		_, err := s.UserForCertificate(t.Context(), proxyauth.MatchEmail, address)
		if (err == nil) != isFound {
			t.Errorf("%s: %v, want found %v", step, err, isFound)
		}
	}

	s := signIn(false, email, disabledAt.Add(-time.Hour))

	t.Cleanup(func() {
		_, _ = db.Exec(context.WithoutCancel(t.Context()), `DELETE FROM users WHERE oidc_subject = $1`, subject)
	})
	check(s, "after a sign-in", email, true)

	check(signIn(true, "x"+email, time.Now()), "a read-only issuer's address", "x"+email, false)
	check(signIn(false, "", time.Now()), "a token without the claim", email, true)

	if err := s.DisableUser(t.Context(), subject, disabledAt); err != nil {
		t.Fatal(err)
	}

	check(s, "disabled", email, false)
	check(signIn(false, email, disabledAt.Add(-time.Second)), "an older token", email, false)
	check(signIn(true, email, time.Now()), "a read-only issuer's token", email, false)
	check(signIn(false, email, time.Now()), "a newer token", email, true)
}
