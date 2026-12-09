// Package audit records who changed what, and who signed in, in the audit
// log, and reads it back for administrators.
package audit

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// Action names what an entry records.
type Action string

// Actions.
const (
	ActionLogin       Action = "auth.login"
	ActionLoginFailed Action = "auth.login_failed"
	ActionLogout      Action = "auth.logout"
	ActionUserCreate  Action = "user.create"
	ActionUserUpdate  Action = "user.update"
	ActionUserDelete  Action = "user.delete"
	ActionTokenCreate Action = "token.create"
	ActionTokenRevoke Action = "token.revoke"
	// ActionAPIKeyCreate and ActionAPIKeyDelete target the API key; Details
	// names the user it acts as.
	ActionAPIKeyCreate Action = "api_key.create"
	ActionAPIKeyDelete Action = "api_key.delete"
	// The sync remote actions target the sync remote.
	ActionSyncRemoteCreate  Action = "sync_remote.create"
	ActionSyncRemoteUpdate  Action = "sync_remote.update"
	ActionSyncRemoteDelete  Action = "sync_remote.delete"
	ActionSyncRemoteTrigger Action = "sync_remote.trigger"
	ActionUnitCreate        Action = "unit.create"
	ActionUnitUpdate        Action = "unit.update"
	ActionUnitDelete        Action = "unit.delete"
	// ActionUnitRequestAck is an acknowledged FMS 0, 5 or 9 request.
	ActionUnitRequestAck Action = "unit.request_ack"
	// ActionUnitAlarmCreate and ActionUnitAlarmUpdate are an alarm sent to
	// the unit, new or replacing one with the same reference ID; Details
	// holds the alarm's ID, title and reference ID.
	ActionUnitAlarmCreate Action = "unit.alarm_create"
	ActionUnitAlarmUpdate Action = "unit.alarm_update"
	// ActionSettingsUpdate has no target; Details names the changed fields.
	ActionSettingsUpdate Action = "settings.update"
)

// Target types of entries.
const (
	TargetUser       = "user"
	TargetToken      = "token"
	TargetUnit       = "unit"
	TargetAPIKey     = "api_key"
	TargetSyncRemote = "sync_remote"
)

// DefaultLimit and MaxLimit bound how many entries List returns.
const (
	DefaultLimit = 100
	MaxLimit     = 500
)

// Entry is an action to record.
type Entry struct {
	Action Action
	// Actor is who acted; nil for anonymous requests, which may name the
	// claimed user in ActorName instead.
	Actor      *domain.User
	ActorName  string
	TargetType string
	TargetID   string
	TargetName string
	Details    map[string]any
	RemoteAddr string
}

// Filter selects entries for List. Zero fields don't filter.
type Filter struct {
	Limit int
	// BeforeID continues a listing after its last (oldest) entry.
	BeforeID   uint
	Action     Action
	ActorID    uint
	TargetType string
	TargetID   string
	Since, To  time.Time
}

// Service records and lists audit entries.
type Service struct {
	db *pgxpool.Pool
}

// NewService returns a Service on db.
func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

// Record stores e. It runs after the action has succeeded, so a failure is
// only logged instead of failing a request whose change is already made.
func (s *Service) Record(ctx context.Context, e Entry) {
	var actorID *uint

	actorName := e.ActorName
	if e.Actor != nil {
		actorID, actorName = &e.Actor.ID, e.Actor.Username
	}
	// The request may already be canceled once the client has its response;
	// the entry must be stored anyway.
	ctx = context.WithoutCancel(ctx)

	_, err := s.db.Exec(ctx, `
		INSERT INTO audit_logs (created_at, actor_id, actor_name, action, target_type, target_id, target_name, details, remote_addr)
		VALUES (now(), $1, $2, $3, $4, $5, $6, $7, $8)`,
		actorID, actorName, string(e.Action), e.TargetType, e.TargetID, e.TargetName, postgres.JSONOrNull(e.Details), e.RemoteAddr)
	if err != nil {
		slog.Error("record audit log entry", "action", e.Action, "err", err)
	}
}

// List returns the entries matching f, newest first.
func (s *Service) List(ctx context.Context, f Filter) ([]domain.AuditLog, error) {
	if f.Limit <= 0 || f.Limit > MaxLimit {
		f.Limit = DefaultLimit
	}

	where := filterWhere(f)
	// IDs grow with time, so ordering by them alone is newest first and
	// makes BeforeID a stable cursor.
	entries, err := postgres.All[domain.AuditLog](ctx, s.db,
		`SELECT `+columns+` FROM audit_logs`+where.SQL()+
			` ORDER BY id DESC LIMIT `+strconv.Itoa(f.Limit), where.Args()...)
	if err != nil {
		return nil, fmt.Errorf("list audit log: %w", err)
	}

	return entries, nil
}

const columns = `id, created_at, actor_id, actor_name, action, target_type, target_id, target_name, details, remote_addr`

func filterWhere(f Filter) *postgres.Where {
	where := &postgres.Where{}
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

// Cleanup periodically deletes entries older than retention until ctx is
// done.
func (s *Service) Cleanup(ctx context.Context, retention, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tag, err := s.db.Exec(ctx, `DELETE FROM audit_logs WHERE created_at < $1`, time.Now().Add(-retention))
			if err != nil {
				slog.Error("cleanup audit log", "err", err)
			} else if tag.RowsAffected() > 0 {
				slog.Info("cleaned up audit log", "deleted", tag.RowsAffected())
			}
		}
	}
}
