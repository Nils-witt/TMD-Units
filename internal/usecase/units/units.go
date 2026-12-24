// Package units reads and changes the units, their positions, FMS status,
// requests and notifications, and streams their changes.
package units

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/usecase/events"
)

// Store keeps the units. Its writes validate their input with the domain
// rules and run in one transaction each.
type Store interface {
	// List returns all units with their relations, ordered by name.
	List(ctx context.Context) ([]domain.Unit, error)
	// Get returns the unit with its relations, or domain.ErrUnitNotFound.
	Get(ctx context.Context, id uuid.UUID) (*domain.Unit, error)
	// Create stores a new unit made from in by by.
	Create(ctx context.Context, in domain.UnitInput, by *domain.User) (*domain.Unit, error)
	// Patch applies patch to the input of the local unit under its row lock
	// and writes the fields that changed, which it returns. A mirrored unit
	// is domain.ErrUnitSynced.
	Patch(ctx context.Context, id uuid.UUID, patch func(*domain.UnitInput), by *domain.User) ([]domain.Field, error)
	// Delete removes the local unit and returns it as it was. A mirrored unit
	// is domain.ErrUnitSynced.
	Delete(ctx context.Context, id uuid.UUID) (*domain.Unit, error)
	// History returns up to limit entries of the unit's position history,
	// newest first, measured between the non-zero ones of since and to.
	History(ctx context.Context, id uuid.UUID, limit int, since, to time.Time) ([]domain.UnitPosition, error)
	// PositionsAt returns each unit's newest position history entry measured
	// at or before at, ordered by unit; units without one are left out.
	PositionsAt(ctx context.Context, at time.Time) ([]domain.UnitPosition, error)
	// InsertHistoryPosition adds p to the local unit's position history,
	// leaving the unit as it is, unless the history already has a position
	// measured at that time. A mirrored unit is domain.ErrUnitSynced.
	InsertHistoryPosition(ctx context.Context, unitID uuid.UUID, p domain.Position, by *domain.User) error
	// DeleteHistoryBefore deletes the position history measured before
	// cutoff, except each unit's newest entry, and returns how many entries
	// it deleted.
	DeleteHistoryBefore(ctx context.Context, cutoff time.Time) (int64, error)
	// SaveNotification stores the normalized notification for the unit,
	// replacing the one it repeats, and reports whether it is new.
	SaveNotification(ctx context.Context, unitID uuid.UUID, in domain.NotificationInput, by *domain.User) (*domain.UnitNotification, bool, error)
	// Notifications returns the unit's notifications that filter selects,
	// newest first.
	Notifications(ctx context.Context, unitID uuid.UUID, filter domain.NotificationFilter) ([]domain.UnitNotification, error)
	// NotificationsChangedAfter returns every unit's notifications of kinds,
	// or of any kind without them, changed after t, oldest change first, with
	// their units' names.
	NotificationsChangedAfter(ctx context.Context, t time.Time, kinds []domain.NotificationKind) ([]domain.UnitNotification, error)
	// Import creates or updates a unit for each row, all or none.
	Import(ctx context.Context, rows []domain.ImportRow, by *domain.User) ([]domain.ImportedUnit, error)
	// UpsertSynced creates or updates the mirror of the remote's unit id and
	// reports whether it created it and whether anything changed. A unit
	// with this ID not mirrored from remoteID is domain.ErrNotMirrored.
	UpsertSynced(ctx context.Context, remoteID, id uuid.UUID, in domain.UnitInput) (created, changed bool, err error)
	// DeleteSynced deletes the unit mirrored from remoteID with this ID and
	// reports whether there was one.
	DeleteSynced(ctx context.Context, remoteID, id uuid.UUID) (bool, error)
	// SyncedIDs returns the IDs of the units mirrored from remoteID.
	SyncedIDs(ctx context.Context, remoteID uuid.UUID) ([]uuid.UUID, error)
}

// Service reads and changes units, and publishes every change it makes.
type Service struct {
	store  Store
	events *events.Broker
}

// NewService returns a Service on store.
func NewService(store Store) *Service {
	return &Service{store: store, events: events.NewBroker()}
}

// Subscribe streams every successful create, update and delete; see
// events.Broker.Subscribe.
func (s *Service) Subscribe() (<-chan domain.Event, func()) {
	return s.events.Subscribe()
}

// List returns all units, ordered by name.
func (s *Service) List(ctx context.Context) ([]domain.Unit, error) {
	return s.store.List(ctx)
}

// Get returns the unit with id, or domain.ErrUnitNotFound.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*domain.Unit, error) {
	return s.store.Get(ctx, id)
}

// Create stores a new unit made by by.
func (s *Service) Create(ctx context.Context, in domain.UnitInput, by *domain.User) (*domain.Unit, error) {
	unit, err := s.store.Create(ctx, in, by)
	if err != nil {
		return nil, err
	}

	unit.CreatedBy, unit.UpdatedBy = by, by
	s.events.Publish(domain.Event{Type: domain.EventCreated, ID: unit.ID, Unit: unit})

	return unit, nil
}

// Update replaces the unit's editable fields with in, except the position,
// the status and the status requests, which only SetPosition, SetStatus and
// AcknowledgeRequest change; in.Position, in.Status and in.StatusRequests are
// ignored. A nil in.GroupIDs keeps the unit's groups. It also returns which
// fields changed (see domain.Changed).
func (s *Service) Update(ctx context.Context, id uuid.UUID, in domain.UnitInput, by *domain.User) (*domain.Unit, []domain.Field, error) {
	return s.Patch(ctx, id, func(cur *domain.UnitInput) {
		pos, status, requests, groupIDs := cur.Position, cur.Status, cur.StatusRequests, cur.GroupIDs
		*cur = in

		cur.Position, cur.Status, cur.StatusRequests = pos, status, requests
		if in.GroupIDs == nil {
			cur.GroupIDs = groupIDs
		}
	}, by)
}

// SetPosition sets the unit's position, or clears it when p is nil, and
// records a new one in the position history. Setting the current position
// again changes nothing (see Patch).
func (s *Service) SetPosition(ctx context.Context, id uuid.UUID, p *domain.Position, by *domain.User) (*domain.Unit, error) {
	unit, _, err := s.Patch(ctx, id, func(in *domain.UnitInput) { in.Position = p }, by)
	return unit, err
}

// SetStatus sets the unit's FMS status, or clears it when st is nil. Setting
// the current status again changes nothing, even with a newer timestamp, so
// repeated reports send no event.
//
// A request code (see domain.IsRequestCode) keeps the status and replaces the
// unit's request of that code instead, pending again even if the old one was
// acknowledged. Only a repeat with the same timestamp changes nothing.
func (s *Service) SetStatus(ctx context.Context, id uuid.UUID, st *domain.Status, by *domain.User) (*domain.Unit, error) {
	unit, _, err := s.Patch(ctx, id, func(in *domain.UnitInput) {
		if st != nil && domain.IsRequestCode(st.Code) {
			ts := st.Timestamp.UTC()

			requests := make([]domain.StatusRequest, 0, len(in.StatusRequests)+1)
			for _, r := range in.StatusRequests {
				if r.Code != st.Code {
					requests = append(requests, r)
				} else if r.Timestamp.Equal(ts) {
					return
				}
			}

			requests = append(requests, domain.StatusRequest{Code: st.Code, Timestamp: ts})
			in.StatusRequests = requests

			return
		}

		if st != nil && in.Status != nil && in.Status.Code == st.Code {
			return
		}

		in.Status = st
	}, by)

	return unit, err
}

// AcknowledgeRequest marks the unit's pending request of code as
// acknowledged by by. Acknowledging it again changes nothing. A unit without
// that request is domain.ErrRequestNotFound; one mirrored from another
// instance is domain.ErrUnitSynced, as it can only be acknowledged there.
func (s *Service) AcknowledgeRequest(ctx context.Context, id uuid.UUID, code int, by *domain.User) (*domain.Unit, error) {
	found := false

	unit, _, err := s.Patch(ctx, id, func(in *domain.UnitInput) {
		for i, r := range in.StatusRequests {
			if r.Code != code {
				continue
			}

			found = true

			if r.AcknowledgedAt != nil {
				return
			}

			now, name := time.Now().UTC(), by.Username
			in.StatusRequests = slices.Clone(in.StatusRequests)
			in.StatusRequests[i].AcknowledgedAt, in.StatusRequests[i].AcknowledgedBy = &now, &name

			return
		}
	}, by)
	if err != nil {
		return nil, err
	}

	if !found {
		return nil, domain.ErrRequestNotFound
	}

	return unit, nil
}

// Patch updates the unit like Update, with the input patch makes of the
// unit's current fields. It runs under the row lock, so concurrent patches of
// different fields don't overwrite each other. A patch that changes nothing
// writes nothing: the unit keeps its updated_at and updated_by, and no event
// is published.
func (s *Service) Patch(ctx context.Context, id uuid.UUID, patch func(*domain.UnitInput), by *domain.User) (*domain.Unit, []domain.Field, error) {
	changed, err := s.store.Patch(ctx, id, patch, by)
	if err != nil {
		return nil, nil, err
	}

	updated, err := s.store.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}

	if len(changed) > 0 {
		s.events.Publish(domain.Event{Type: domain.EventUpdated, ID: id, Unit: updated})
	}

	return updated, changed, nil
}

// Delete removes the unit and returns it as it was. Units synced from another
// instance can't be deleted (domain.ErrUnitSynced).
func (s *Service) Delete(ctx context.Context, id uuid.UUID) (*domain.Unit, error) {
	unit, err := s.store.Delete(ctx, id)
	if err != nil {
		return nil, err
	}

	s.events.Publish(domain.Event{Type: domain.EventDeleted, ID: id})

	return unit, nil
}

// History returns up to limit entries of the unit's position history, newest
// measurement first. A non-zero since leaves out positions measured before it,
// a non-zero to those measured after it.
func (s *Service) History(ctx context.Context, id uuid.UUID, limit int, since, to time.Time) ([]domain.UnitPosition, error) {
	return s.store.History(ctx, id, clampLimit(limit), since, to)
}

// PositionsAt returns where each unit was at the time at: its newest position
// history entry measured at or before it. Units without one (none yet, or
// pruned by the history's retention) are left out.
func (s *Service) PositionsAt(ctx context.Context, at time.Time) ([]domain.UnitPosition, error) {
	return s.store.PositionsAt(ctx, at)
}

// CleanupHistory periodically deletes position history entries measured
// more than retention ago until ctx is done. Each unit's newest entry is
// kept, so its current position stays in its history.
func (s *Service) CleanupHistory(ctx context.Context, retention, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			deleted, err := s.store.DeleteHistoryBefore(ctx, time.Now().Add(-retention))
			if err != nil {
				slog.Error("cleanup position history", "err", err)
			} else if deleted > 0 {
				slog.Info("cleaned up position history", "deleted", deleted)
			}
		}
	}
}

// Notify stores a notification for the unit and reports whether it is new.
// With a reference ID, one that repeats a notification the unit already has
// replaces it instead (created is then false). Notifications can be sent to
// mirrored units too: they stay on this instance. The returned
// notification's Unit has only its ID and name.
func (s *Service) Notify(ctx context.Context, unitID uuid.UUID, in domain.NotificationInput, by *domain.User) (*domain.UnitNotification, bool, error) {
	if err := domain.NormalizeNotification(&in); err != nil {
		return nil, false, err
	}

	n, created, err := s.store.SaveNotification(ctx, unitID, in, by)
	if err != nil {
		return nil, false, err
	}

	s.events.Publish(domain.Event{Type: domain.EventNotification, ID: unitID, Notification: n})

	return n, created, nil
}

// Notifications returns the unit's notifications that filter selects, newest
// first.
func (s *Service) Notifications(ctx context.Context, unitID uuid.UUID, filter domain.NotificationFilter) ([]domain.UnitNotification, error) {
	filter.Limit = clampLimit(filter.Limit)

	return s.store.Notifications(ctx, unitID, filter)
}

// NotificationsChangedAfter returns every unit's notifications of kinds, or
// of any kind without them, received or updated after t, oldest change first,
// with their units' names.
func (s *Service) NotificationsChangedAfter(ctx context.Context, t time.Time, kinds []domain.NotificationKind) ([]domain.UnitNotification, error) {
	return s.store.NotificationsChangedAfter(ctx, t, kinds)
}

// Import creates or updates a unit for each row, all in one transaction: on
// any error nothing is imported, and the error names the row's line. A row
// updates the unit with its ID or, failing that, its name, and creates a new
// unit otherwise. Units synced from another instance can't be imported over
// (domain.ErrUnitSynced). Group names must exist (domain.ErrGroupNotFound).
func (s *Service) Import(ctx context.Context, rows []domain.ImportRow, by *domain.User) ([]domain.ImportedUnit, error) {
	result, err := s.store.Import(ctx, rows, by)
	if err != nil {
		return nil, err
	}

	for i := range result {
		item := &result[i]
		if !item.Created && len(item.Changed) == 0 {
			continue
		}

		unit, err := s.store.Get(ctx, item.Unit.ID)
		if err != nil {
			return nil, err
		}

		item.Unit = unit
		s.publishWrite(item.Created, unit)
	}

	return result, nil
}

// UpsertSynced mirrors a unit of the sync remote remoteID (see
// infrastructure/remotesync) under the same ID: it creates the unit or
// updates it to in, recording position changes in its history without a
// user. It reports whether anything changed; an unchanged unit is not written
// and publishes no event. A unit with this ID that isn't mirrored from
// remoteID is left alone (domain.ErrNotMirrored), so two instances syncing
// from each other don't take over each other's units.
func (s *Service) UpsertSynced(ctx context.Context, remoteID, id uuid.UUID, in domain.UnitInput) (bool, error) {
	created, changed, err := s.store.UpsertSynced(ctx, remoteID, id, in)
	if err != nil || !changed {
		return false, err
	}

	unit, err := s.store.Get(ctx, id)
	if err != nil {
		return true, err
	}

	s.publishWrite(created, unit)

	return true, nil
}

// DeleteSynced deletes the unit mirrored from remoteID with this ID. It
// reports whether there was one.
func (s *Service) DeleteSynced(ctx context.Context, remoteID, id uuid.UUID) (bool, error) {
	deleted, err := s.store.DeleteSynced(ctx, remoteID, id)
	if err != nil || !deleted {
		return false, err
	}

	s.events.Publish(domain.Event{Type: domain.EventDeleted, ID: id})

	return true, nil
}

// SyncedIDs returns the IDs of the units mirrored from remoteID.
func (s *Service) SyncedIDs(ctx context.Context, remoteID uuid.UUID) ([]uuid.UUID, error) {
	return s.store.SyncedIDs(ctx, remoteID)
}

// publishWrite publishes the creation or update of unit.
func (s *Service) publishWrite(created bool, unit *domain.Unit) {
	typ := domain.EventUpdated
	if created {
		typ = domain.EventCreated
	}

	s.events.Publish(domain.Event{Type: typ, ID: unit.ID, Unit: unit})
}

// clampLimit returns limit, or domain.MaxHistoryLimit when limit is not
// positive or larger.
func clampLimit(limit int) int {
	if limit <= 0 || limit > domain.MaxHistoryLimit {
		return domain.MaxHistoryLimit
	}

	return limit
}
