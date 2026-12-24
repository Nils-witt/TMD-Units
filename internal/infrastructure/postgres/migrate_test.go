package postgres

import (
	"context"
	"crypto/rand"
	_ "embed"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

//go:embed testdata/schema_gorm.sql
var gormSchema string

// openIsolatedDB opens the database in TEST_DATABASE_URL with a new schema
// first on the search path, so a test can migrate from scratch while other
// tests share the public schema. The schema is dropped afterwards. It
// returns the pool and the schema's name.
func openIsolatedDB(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	ctx := t.Context()
	schema := "migrate_" + strings.ToLower(rand.Text()[:12])

	admin, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(admin.Close)

	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		// t.Context is done by now.
		if _, err := admin.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Error(err)
		}
	})

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}

	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	db, err := Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(db.Close)

	return db, schema
}

func TestMigrateIsIdempotent(t *testing.T) {
	t.Parallel()

	db, _ := openIsolatedDB(t)

	for range 2 {
		if err := Migrate(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}
}

// Instances starting together against an empty database must not race:
// AutoMigrate did, failing on a duplicate pg_type key.
func TestMigrateConcurrently(t *testing.T) {
	t.Parallel()

	db, _ := openIsolatedDB(t)

	const instances = 4

	errs := make([]error, instances)

	var wg sync.WaitGroup
	for i := range instances {
		wg.Go(func() { errs[i] = Migrate(t.Context(), db) })
	}

	wg.Wait()

	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// baselineVersion is 00001_baseline.sql, the schema of the last GORM release.
const baselineVersion = 1

// migrateToBaseline applies the migrations up to the baseline only, so the
// later ones don't show up as changes to the GORM schema.
func migrateToBaseline(ctx context.Context, pool *pgxpool.Pool) error {
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	provider, err := newMigrationProvider(db)
	if err != nil {
		return err
	}

	_, err = provider.UpTo(ctx, baselineVersion)

	return err
}

// The baseline must adopt a database the last GORM release migrated without
// changing it, and leave a new database with the same schema; the later
// migrations must then apply to it.
func TestMigrateAdoptsGormSchema(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	adopted, adoptedSchema := openIsolatedDB(t)
	if _, err := adopted.Exec(ctx, gormSchema); err != nil {
		t.Fatal(err)
	}

	before := describeSchema(t, adopted, adoptedSchema)

	for range 2 {
		if err := migrateToBaseline(ctx, adopted); err != nil {
			t.Fatal(err)
		}
	}

	after := describeSchema(t, adopted, adoptedSchema)
	if diff := diffLines(withoutGoose(before), withoutGoose(after)); diff != "" {
		t.Errorf("migrating the GORM schema changed it:\n%s", diff)
	}

	fresh, freshSchema := openIsolatedDB(t)
	if err := migrateToBaseline(ctx, fresh); err != nil {
		t.Fatal(err)
	}

	if diff := diffLines(after, describeSchema(t, fresh, freshSchema)); diff != "" {
		t.Errorf("a new database differs from the adopted GORM one:\n%s", diff)
	}

	for _, db := range []*pgxpool.Pool{adopted, fresh} {
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}

	migrated := describeSchema(t, adopted, adoptedSchema)
	if diff := diffLines(migrated, describeSchema(t, fresh, freshSchema)); diff != "" {
		t.Errorf("after all migrations, a new database differs from the adopted GORM one:\n%s", diff)
	}

	// 00002_oidc_only: passwords are gone, logouts are remembered.
	// 00003_kit_tokens: the API tokens live in tmd-kit's tables.
	// 00004_tracking_keys: tracking apps' keys.
	for _, want := range []struct {
		line string
		has  bool
	}{
		{"column users.password_hash", false},
		{"column users.alarms_only", true},
		{"column provider_logouts.issuer", true},
		{"column sessions.token_hash", false},
		{"column api_tokens.owner", true},
		{"column tracking_keys.key_hash", true},
	} {
		if has := slices.ContainsFunc(migrated, func(l string) bool { return strings.HasPrefix(l, want.line+" ") }); has != want.has {
			t.Errorf("%s present = %t, want %t", want.line, has, want.has)
		}
	}
}

// describeSchema lists the schema's columns, indexes and constraints, one
// sorted line each, with the schema's name left out.
func describeSchema(t *testing.T, db *pgxpool.Pool, schema string) []string {
	t.Helper()

	lines, err := Column[string](t.Context(), db, `
		SELECT format('column %s.%s %s null=%s default=%s', table_name, column_name, data_type, is_nullable,
			coalesce(column_default, '-'))
		FROM information_schema.columns WHERE table_schema = $1
		UNION ALL
		SELECT format('index %s', indexdef) FROM pg_indexes WHERE schemaname = $1
		UNION ALL
		SELECT format('constraint %s %s %s', conrelid::regclass, conname, pg_get_constraintdef(oid))
		FROM pg_constraint WHERE connamespace = $1::regnamespace`, schema)
	if err != nil {
		t.Fatal(err)
	}

	for i, l := range lines {
		lines[i] = strings.ReplaceAll(l, schema+".", "")
	}

	slices.Sort(lines)

	return lines
}

// withoutGoose leaves out goose's version table, which only the migrated
// schema has.
func withoutGoose(lines []string) []string {
	return slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return strings.Contains(l, "goose_db_version") })
}

// diffLines returns the lines only one of a and b has, marked - and +.
func diffLines(a, b []string) string {
	var out strings.Builder

	for _, l := range a {
		if !slices.Contains(b, l) {
			out.WriteString("- " + l + "\n")
		}
	}

	for _, l := range b {
		if !slices.Contains(a, l) {
			out.WriteString("+ " + l + "\n")
		}
	}

	return out.String()
}

// TestMigrateKitTokensDown rolls 00003 back and forward again: the sessions
// table must come back, and tmd-kit's tables be created afresh.
func TestMigrateKitTokensDown(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	db, _ := openIsolatedDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	sqlDB := stdlib.OpenDBFromPool(db)

	t.Cleanup(func() { _ = sqlDB.Close() })

	provider, err := newMigrationProvider(sqlDB)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := provider.DownTo(ctx, 2); err != nil {
		t.Fatalf("migrate down to 00002: %v", err)
	}

	hasTable := func(table string) bool {
		has, err := Exists(ctx, db, `SELECT EXISTS (SELECT 1 FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = $1)`, table)
		if err != nil {
			t.Fatal(err)
		}

		return has
	}

	if !hasTable("sessions") || hasTable("api_tokens") {
		t.Fatal("down did not restore sessions and drop tmd-kit's tables")
	}

	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("migrate up again: %v", err)
	}

	if hasTable("sessions") || !hasTable("api_tokens") {
		t.Fatal("up did not replace sessions with tmd-kit's tables")
	}
}
