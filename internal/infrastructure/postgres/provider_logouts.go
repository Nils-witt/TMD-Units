package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-kit/logout"
)

// providerLogoutRow is a sign-out at the OpenID provider, received by this
// server or announced by another service over the message broker. Rows expire
// (logout.Service prunes them). announced_at NULL marks a logout this server
// received and has still to announce: the table is also the outbox.
type providerLogoutRow struct {
	ID       string    `db:"id"`
	Issuer   string    `db:"issuer"`
	Subject  string    `db:"subject"`
	SID      string    `db:"sid"`
	IssuedAt time.Time `db:"issued_at"`
	Origin   string    `db:"origin"`
}

func (r providerLogoutRow) logout() logout.Logout {
	return logout.Logout{ID: r.ID, Issuer: r.Issuer, Subject: r.Subject, SID: r.SID, IssuedAt: r.IssuedAt, Origin: r.Origin}
}

// ProviderLogoutStore keeps the back-channel logouts of tmd-kit's
// logout.Service.
type ProviderLogoutStore struct{ db *pgxpool.Pool }

var _ logout.Store = (*ProviderLogoutStore)(nil)

// NewProviderLogoutStore returns a ProviderLogoutStore on db.
func NewProviderLogoutStore(db *pgxpool.Pool) *ProviderLogoutStore {
	return &ProviderLogoutStore{db: db}
}

// Add stores l unless its ID is known; announce leaves it to be announced. It
// reports whether l was new.
func (p *ProviderLogoutStore) Add(ctx context.Context, l logout.Logout, announce bool) (bool, error) {
	receivedAt := time.Now()

	var announcedAt *time.Time
	if !announce {
		announcedAt = &receivedAt
	}

	tag, err := p.db.Exec(ctx, `
		INSERT INTO provider_logouts (id, issuer, subject, sid, issued_at, origin, received_at, announced_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT DO NOTHING
	`, l.ID, l.Issuer, l.Subject, l.SID, l.IssuedAt, l.Origin, receivedAt, announcedAt)
	if err != nil {
		return false, fmt.Errorf("store provider logout: %w", err)
	}

	return tag.RowsAffected() == 1, nil
}

const providerLogoutColumns = "id, issuer, subject, sid, issued_at, origin"

// Since returns the logouts issued after t.
func (p *ProviderLogoutStore) Since(ctx context.Context, t time.Time) ([]logout.Logout, error) {
	return p.find(ctx, `SELECT `+providerLogoutColumns+` FROM provider_logouts WHERE issued_at > $1`, t)
}

// Unannounced returns the logouts still to announce, oldest first.
func (p *ProviderLogoutStore) Unannounced(ctx context.Context) ([]logout.Logout, error) {
	return p.find(ctx, `SELECT `+providerLogoutColumns+` FROM provider_logouts WHERE announced_at IS NULL ORDER BY received_at`)
}

func (p *ProviderLogoutStore) find(ctx context.Context, query string, args ...any) ([]logout.Logout, error) {
	rows, err := All[providerLogoutRow](ctx, p.db, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list provider logouts: %w", err)
	}

	out := make([]logout.Logout, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.logout())
	}

	return out, nil
}

// MarkAnnounced records that the logout id was announced.
func (p *ProviderLogoutStore) MarkAnnounced(ctx context.Context, id string) error {
	_, err := p.db.Exec(ctx, `UPDATE provider_logouts SET announced_at = now() WHERE id = $1 AND announced_at IS NULL`, id)
	if err != nil {
		return fmt.Errorf("mark provider logout announced: %w", err)
	}

	return nil
}

// DeleteBefore forgets the logouts issued before t.
func (p *ProviderLogoutStore) DeleteBefore(ctx context.Context, t time.Time) error {
	if _, err := p.db.Exec(ctx, `DELETE FROM provider_logouts WHERE issued_at < $1`, t); err != nil {
		return fmt.Errorf("delete expired provider logouts: %w", err)
	}

	return nil
}
