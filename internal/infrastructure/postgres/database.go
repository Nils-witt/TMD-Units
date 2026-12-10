// Package postgres opens the PostgreSQL pool, applies the schema's goose
// migrations and holds the query helpers the stores share.
package postgres

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"nilswitt.dev/tmd-kit/tokens"
)

// ErrNotFound means a query that needs a row found none.
var ErrNotFound = errors.New("not found")

//go:embed migrations/*.sql
var migrations embed.FS

// Open connects to the PostgreSQL database at dsn and verifies the
// connection.
func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}

	// Bounded so a traffic spike can't open unlimited connections.
	cfg.MaxConns = 25
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	return pool, nil
}

// Migrate applies the pending migrations of migrations/, then tmd-kit's
// token tables (tokens.Migrate), which 00003 dropped the old API tokens for.
// It is safe to run on each startup: goose holds a PostgreSQL advisory lock while it migrates,
// so instances (and test binaries) starting together apply them one after
// the other.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	provider, err := newMigrationProvider(db)
	if err != nil {
		return err
	}

	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}

	if err := tokens.Migrate(ctx, pool); err != nil {
		return fmt.Errorf("apply token migrations: %w", err)
	}

	return nil
}

func newMigrationProvider(db *sql.DB) (*goose.Provider, error) {
	// Instances starting together wait for the one migrating. Retrying every
	// second (goose waits 5) lets them start as soon as it is done; the total
	// wait stays goose's 5 minutes.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return nil, fmt.Errorf("create migration locker: %w", err)
	}

	dir, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, fmt.Errorf("open migrations: %w", err)
	}

	provider, err := goose.NewProvider(goose.DialectPostgres, db, dir, goose.WithSessionLocker(locker))
	if err != nil {
		return nil, fmt.Errorf("create migration provider: %w", err)
	}

	return provider, nil
}

// Querier is what the pool and a transaction share, so a helper can run
// inside a caller's transaction or on its own.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// All scans every row into a T by column name (the fields' db tags). The
// result is never nil, so an empty list encodes as [] in JSON.
func All[T any](ctx context.Context, q Querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}

	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[T])
	if out == nil && err == nil {
		out = []T{}
	}

	return out, err
}

// One is All for one row. No row is ErrNotFound.
func One[T any](ctx context.Context, q Querier, sql string, args ...any) (T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		var zero T
		return zero, err
	}

	out, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[T])
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrNotFound
	}

	return out, err
}

// Column collects a single-column result. Like All it never returns a nil
// slice.
func Column[T any](ctx context.Context, q Querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}

	out, err := pgx.CollectRows(rows, pgx.RowTo[T])
	if out == nil && err == nil {
		out = []T{}
	}

	return out, err
}

// Exists reports whether the query, a SELECT EXISTS (...) or another
// single-boolean query, is true.
func Exists(ctx context.Context, q Querier, sql string, args ...any) (bool, error) {
	var ok bool

	err := q.QueryRow(ctx, sql, args...).Scan(&ok)

	return ok, err
}

// uniqueViolation is PostgreSQL's SQLSTATE for a broken unique constraint.
const uniqueViolation = "23505"

// IsUniqueViolation reports whether err is a broken unique constraint, such
// as a taken username.
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation
}

// Where builds a WHERE clause of AND-ed conditions, numbering the
// placeholders as it goes so optional filters can be added in any order.
type Where struct {
	conds []string
	args  []any
}

// Add appends cond, whose single ? stands for arg.
func (w *Where) Add(cond string, arg any) {
	w.args = append(w.args, arg)
	w.conds = append(w.conds, strings.Replace(cond, "?", "$"+strconv.Itoa(len(w.args)), 1))
}

// SQL is the clause, with a leading space, or "" without conditions.
func (w *Where) SQL() string {
	if len(w.conds) == 0 {
		return ""
	}

	return " WHERE " + strings.Join(w.conds, " AND ")
}

// Args are the conditions' arguments; further ones are numbered from
// len(Args)+1.
func (w *Where) Args() []any { return w.args }

// JSONOrNull is v for a jsonb column, or SQL NULL when v is a nil map, slice
// or pointer, as the GORM releases stored those, rather than the JSON null.
func JSONOrNull(v any) any {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return nil
	}

	if k := rv.Kind(); (k == reflect.Map || k == reflect.Slice || k == reflect.Pointer) && rv.IsNil() {
		return nil
	}

	return v
}
