// Package audit records who changed what, and who signed in, in the audit
// log, and reads it back for administrators.
package audit

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"nilswitt.dev/tmd-units/internal/domain"
)

// Action names what an entry records.
type Action string

// Actions. Sign-ins happen at the OpenID Connect provider now; the auth.*
// actions remain for the entries earlier versions wrote. ActionUserCreate is
// a new notification receiver, or a local account in entries of earlier versions.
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
	// ActionUnitNotificationCreate and ActionUnitNotificationUpdate are a
	// notification sent to the unit, new or replacing the one it repeats;
	// Details holds its ID, kind, title and reference ID. Entries of earlier
	// versions have unit.alarm_create and unit.alarm_update instead.
	ActionUnitNotificationCreate Action = "unit.notification_create"
	ActionUnitNotificationUpdate Action = "unit.notification_update"
	// ActionTrackingKeyCreate and ActionTrackingKeyDelete target a unit's
	// tracking key, named by its label; Details holds the unit's ID and name.
	ActionTrackingKeyCreate Action = "tracking_key.create"
	ActionTrackingKeyDelete Action = "tracking_key.delete"
	// ActionSettingsUpdate has no target; Details names the changed fields.
	ActionSettingsUpdate Action = "settings.update"
)

// Target types of entries.
const (
	TargetUser        = "user"
	TargetToken       = "token"
	TargetUnit        = "unit"
	TargetAPIKey      = "api_key"
	TargetSyncRemote  = "sync_remote"
	TargetTrackingKey = "tracking_key"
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

// Store keeps the audit log.
type Store interface {
	// Insert stores e, made now.
	Insert(ctx context.Context, e Entry) error
	// List returns up to f.Limit entries matching f, newest first.
	List(ctx context.Context, f Filter) ([]domain.AuditLog, error)
	// DeleteBefore deletes the entries made before cutoff and returns how
	// many it deleted.
	DeleteBefore(ctx context.Context, cutoff time.Time) (int64, error)
}

// Service records and lists audit entries.
type Service struct {
	store    Store
	readOnly bool
}

// NewService returns a Service on store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// NewReadOnlyService returns a Service for a read-only cache, whose audit log
// is the cloud's: what happens at the cache itself goes to the server log.
func NewReadOnlyService(store Store) *Service {
	return &Service{store: store, readOnly: true}
}

// Record stores e. It runs after the action has succeeded, so a failure is
// only logged instead of failing a request whose change is already made.
func (s *Service) Record(ctx context.Context, e Entry) {
	if s.readOnly {
		slog.Info("not in the audit log of a read-only cache", "action", e.Action, "target", e.TargetName)
		return
	}

	// The request may already be canceled once the client has its response;
	// the entry must be stored anyway.
	if err := s.store.Insert(context.WithoutCancel(ctx), e); err != nil {
		slog.Error("record audit log entry", "action", e.Action, "err", err)
	}
}

// List returns the entries matching f, newest first. A Limit that is not
// positive or above MaxLimit is DefaultLimit.
func (s *Service) List(ctx context.Context, f Filter) ([]domain.AuditLog, error) {
	if f.Limit <= 0 || f.Limit > MaxLimit {
		f.Limit = DefaultLimit
	}

	entries, err := s.store.List(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("list audit log: %w", err)
	}

	return entries, nil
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
			deleted, err := s.store.DeleteBefore(ctx, time.Now().Add(-retention))
			if err != nil {
				slog.Error("cleanup audit log", "err", err)
			} else if deleted > 0 {
				slog.Info("cleaned up audit log", "deleted", deleted)
			}
		}
	}
}
