package accounts

import (
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-kit/tokens"
	"nilswitt.dev/tmd-kit/tokens/apitoken"

	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
)

func newTestService(db *pgxpool.Pool) *Service {
	return NewService(db, apitoken.New(db, TokenService, nil))
}

// randomClient returns a service name tokens.ServiceOwner accepts.
func randomClient() string { return "test-" + strings.ToLower(rand.Text()[:8]) }

// TestReplaceServiceToken needs a scratch PostgreSQL database in
// TEST_DATABASE_URL (see TestSyncOIDCGroups).
func TestReplaceServiceToken(t *testing.T) {
	t.Parallel()

	db := postgrestest.Open(t)
	s := newTestService(db)
	ctx := t.Context()
	client := randomClient()

	first, expiresAt, err := s.ReplaceServiceToken(ctx, client, "i1", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	if d := time.Until(expiresAt); d < 23*time.Hour || d > 25*time.Hour {
		t.Errorf("expires in %s, want about 24h", d)
	}

	caller, err := s.Authenticate(ctx, first)
	if err != nil {
		t.Fatal(err)
	}

	if u := caller.User; u.Username != serviceOwnerPrefix+client || u.IsAdmin || u.SSO() {
		t.Fatalf("token acts as %+v, want a plain service account", u)
	}

	if p := caller.Principal; p == nil || p.Subject != serviceOwnerPrefix+client || p.IsOIDC() {
		t.Fatalf("principal = %+v, want the service account's api token", p)
	}

	other, _, err := s.ReplaceServiceToken(ctx, client, "i2", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	second, _, err := s.ReplaceServiceToken(ctx, client, "i1", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.UserForToken(ctx, first); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("replaced token: err = %v, want ErrInvalidSession", err)
	}

	for name, token := range map[string]string{"new token": second, "other instance's token": other} {
		if u, err := s.UserForToken(ctx, token); err != nil || u.ID != caller.User.ID {
			t.Errorf("%s: user %v, err %v; want the service account", name, u, err)
		}
	}
}

// TestServiceAccountTakenByPerson needs a scratch PostgreSQL database in
// TEST_DATABASE_URL (see TestSyncOIDCGroups).
func TestServiceAccountTakenByPerson(t *testing.T) {
	t.Parallel()

	db := postgrestest.Open(t)
	s := newTestService(db)
	ctx := t.Context()

	// A provider's account under a service's name (its preferred_username
	// can be anything) is never handed out.
	taken := randomClient()
	if _, err := db.Exec(ctx, `
		INSERT INTO users (username, is_admin, oidc_issuer, oidc_subject, created_at, updated_at)
		VALUES ($1, false, 'https://issuer.example', $2, now(), now())`, serviceOwnerPrefix+taken, "sub-"+taken); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.ReplaceServiceToken(ctx, taken, "i1", 24*time.Hour); !errors.Is(err, ErrNotServiceUser) {
		t.Errorf("replace: err = %v, want ErrNotServiceUser", err)
	}

	if err := s.CheckServiceAccount(ctx, taken); !errors.Is(err, tokens.ErrInvalid) {
		t.Errorf("check: err = %v, want tokens.ErrInvalid", err)
	}

	if err := s.CheckServiceAccount(ctx, randomClient()); err != nil {
		t.Errorf("check a new service account: %v", err)
	}

	if _, _, err := s.ReplaceServiceToken(ctx, "Not Valid", "i1", time.Hour); !errors.Is(err, tokens.ErrInvalid) {
		t.Errorf("invalid client: err = %v, want tokens.ErrInvalid", err)
	}
}

// TestUserAPIToken needs a scratch PostgreSQL database in TEST_DATABASE_URL
// (see TestSyncOIDCGroups).
func TestUserAPIToken(t *testing.T) {
	t.Parallel()

	db := postgrestest.Open(t)
	apiTokens := apitoken.New(db, TokenService, nil)
	s := NewService(db, apiTokens)
	ctx := t.Context()

	sub := "sub-" + rand.Text()[:8]
	user := postgrestest.CreateUser(t, db, "tok-"+rand.Text()[:8])

	if _, err := db.Exec(ctx, `UPDATE users SET oidc_issuer = 'https://issuer.example', oidc_subject = $2 WHERE id = $1`, user.ID, sub); err != nil {
		t.Fatal(err)
	}

	issue := func(owner string) string {
		t.Helper()

		_, secret, err := apiTokens.Issue(ctx, apitoken.Spec{Owner: owner, Name: "t", CreatedBy: owner})
		if err != nil {
			t.Fatal(err)
		}

		return secret
	}

	secret := issue(sub)

	caller, err := s.Authenticate(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}

	if caller.User.ID != user.ID || caller.ReadOnly || caller.Principal == nil || caller.Principal.Subject != sub {
		t.Fatalf("caller = %+v, want %s's api token", caller, user.Username)
	}

	// A token of a subject without an account (deleted, or never signed in
	// here) is refused, not provisioned.
	if _, err := s.Authenticate(ctx, issue("sub-gone-"+rand.Text()[:8])); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("owner without account: err = %v, want ErrInvalidSession", err)
	}

	if n, err := s.RevokeOwner(ctx, sub); err != nil || n != 1 {
		t.Fatalf("revoke owner: %d, %v", n, err)
	}

	if _, err := s.Authenticate(ctx, secret); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("revoked: err = %v, want ErrInvalidSession", err)
	}
}

// TestNotificationReceiverAccount needs a scratch PostgreSQL database in
// TEST_DATABASE_URL (see TestSyncOIDCGroups).
func TestNotificationReceiverAccount(t *testing.T) {
	t.Parallel()

	s := newTestService(postgrestest.Open(t))
	ctx := t.Context()
	client := randomClient()

	receiver, err := s.CreateNotificationReceiver(ctx, client)
	if err != nil {
		t.Fatal(err)
	}

	if receiver.Username != serviceOwnerPrefix+client || !receiver.NotificationsOnly || receiver.IsAdmin {
		t.Errorf("created %+v, want a service account for alarms only", receiver)
	}

	if _, err := s.CreateNotificationReceiver(ctx, client); !errors.Is(err, ErrServiceAccountExists) {
		t.Errorf("create again: err = %v, want ErrServiceAccountExists", err)
	}

	if _, err := s.CreateNotificationReceiver(ctx, "Not Valid"); !errors.Is(err, tokens.ErrInvalid) {
		t.Errorf("invalid name: err = %v, want tokens.ErrInvalid", err)
	}

	secret, _, err := s.ReplaceServiceToken(ctx, client, "i1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	if u, err := s.UserForToken(ctx, secret); err != nil || u.ID != receiver.ID || !u.NotificationsOnly {
		t.Fatalf("token acts as %+v, %v; want the notification receiver", u, err)
	}

	if _, err := s.DeleteUser(ctx, receiver.ID); err != nil {
		t.Fatal(err)
	}

	// It must not come back as a service account with full access.
	if _, err := s.UserForToken(ctx, secret); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("token of the deleted receiver: err = %v, want ErrInvalidSession", err)
	}
}
