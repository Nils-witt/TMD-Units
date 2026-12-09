package postgres

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
)

const auditColumns = `id, created_at, actor_id, actor_name, action, target_type, target_id, target_name, details, remote_addr`

// AuditStore keeps the audit log in the audit_logs table.
type AuditStore struct {
	db *pgxpool.Pool
}

// NewAuditStore returns an AuditStore on db.
func NewAuditStore(db *pgxpool.Pool) *AuditStore {
	return &AuditStore{db: db}
}

// Insert stores e, made now. A nil e.Actor keeps e.ActorName, the name an
// anonymous request claimed.
func (s *AuditStore) Insert(ctx context.Context, e audit.Entry) error {
	var actorID *uint

	actorName := e.ActorName
	if e.Actor != nil {
		actorID, actorName = &e.Actor.ID, e.Actor.Username
	}

	_, err := s.db.Exec(ctx, `
		INSERT INTO audit_logs (created_at, actor_id, actor_name, action, target_type, target_id, target_name, details, remote_addr)
		VALUES (now(), $1, $2, $3, $4, $5, $6, $7, $8)`,
		actorID, actorName, string(e.Action), e.TargetType, e.TargetID, e.TargetName, JSONOrNull(e.Details), e.RemoteAddr)

	return err
}

// List returns up to f.Limit entries matching f, newest first.
func (s *AuditStore) List(ctx context.Context, f audit.Filter) ([]domain.AuditLog, error) {
	where := auditWhere(f)
	// IDs grow with time, so ordering by them alone is newest first and
	// makes BeforeID a stable cursor.
	return All[domain.AuditLog](ctx, s.db,
		`SELECT `+auditColumns+` FROM audit_logs`+where.SQL()+
			` ORDER BY id DESC LIMIT `+strconv.Itoa(f.Limit), where.Args()...)
}

// DeleteBefore deletes the entries made before cutoff.
func (s *AuditStore) DeleteBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM audit_logs WHERE created_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}

	return tag.RowsAffected(), nil
}

func auditWhere(f audit.Filter) *Where {
	where := &Where{}
	if f.BeforeID != 0 {
		where.Add("id < ?", f.BeforeID)
	}

	if f.Action != "" {
		where.Add("action = ?", string(f.Action))
	}

	if f.ActorID != 0 {
		where.Add("actor_id = ?", f.ActorID)
	}

	if f.TargetType != "" {
		where.Add("target_type = ?", f.TargetType)
	}

	if f.TargetID != "" {
		where.Add("target_id = ?", f.TargetID)
	}

	if !f.Since.IsZero() {
		where.Add("created_at >= ?", f.Since)
	}

	if !f.To.IsZero() {
		where.Add("created_at <= ?", f.To)
	}

	return where
}
