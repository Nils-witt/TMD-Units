// Package postgrestest gives the database tests of other packages a migrated
// PostgreSQL database and the rows they set up directly.
package postgrestest

import (
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// Open connects to the scratch PostgreSQL database in TEST_DATABASE_URL,
// e.g. postgres://app:app@localhost:5432/app_test?sslmode=disable, and
// migrates it. It skips the test when the variable isn't set. Tests running
// in parallel share the database, so they keep apart by random names.
func Open(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := Skip(t)

	db, err := postgres.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(db.Close)

	// goose's session lock serializes the parallel tests' migrations.
	if err := postgres.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}

	return db
}

// OpenOwn is Open with a database of its own next to the scratch database,
// created anew, for a test about everything in it.
func OpenOwn(t *testing.T, name string) *pgxpool.Pool {
	t.Helper()

	base, err := postgres.Open(t.Context(), Skip(t))
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()

	for _, sql := range []string{"DROP DATABASE IF EXISTS " + name + " WITH (FORCE)", "CREATE DATABASE " + name} {
		if _, err := base.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}

	cfg := base.Config()
	cfg.ConnConfig.Database = name

	db, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(db.Close)

	if err := postgres.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}

	return db
}

// Skip skips the test without TEST_DATABASE_URL and returns it otherwise.
func Skip(t *testing.T) string {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	return dsn
}

// CreateUser stores a user who isn't an administrator and isn't linked to the provider.
func CreateUser(t *testing.T, db *pgxpool.Pool, username string) *domain.User {
	t.Helper()

	now := time.Now()
	user := &domain.User{Username: username, CreatedAt: now, UpdatedAt: now}

	err := db.QueryRow(t.Context(), `
		INSERT INTO users (username, is_admin, created_at, updated_at)
		VALUES ($1, false, $2, $2) RETURNING id`, username, now).Scan(&user.ID)
	if err != nil {
		t.Fatal(err)
	}

	return user
}

// CreateGroup stores a group.
func CreateGroup(t *testing.T, db *pgxpool.Pool, name string) *domain.Group {
	t.Helper()

	now := time.Now()
	group := &domain.Group{Name: name, CreatedAt: now, UpdatedAt: now}

	err := db.QueryRow(t.Context(), `
		INSERT INTO groups (name, created_at, updated_at) VALUES ($1, $2, $2) RETURNING id`, name, now).Scan(&group.ID)
	if err != nil {
		t.Fatal(err)
	}

	return group
}

// CreateSyncRemote stores remote as it is.
func CreateSyncRemote(t *testing.T, db *pgxpool.Pool, remote *domain.SyncRemote) {
	t.Helper()

	remote.CreatedAt = time.Now()
	remote.UpdatedAt = remote.CreatedAt

	_, err := db.Exec(t.Context(), `
		INSERT INTO sync_remotes (id, name, base_url, poll_interval_sec, enabled, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $6)`,
		remote.ID, remote.Name, remote.BaseURL, remote.PollIntervalSec, remote.Enabled, remote.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
}
