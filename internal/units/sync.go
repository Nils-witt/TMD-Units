package units

import (
	"context"
	"errors"
	"fmt"

	"nilswitt.dev/tmd-units/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UpsertSynced mirrors a unit of the sync remote remoteID (see internal/sync)
// under the same ID: it creates the unit or updates it to in, recording
// position changes in its history without a user. It reports whether anything
// changed; an unchanged unit is not written and publishes no event. A unit
// with this ID that isn't mirrored from remoteID is left alone
// (ErrNotMirrored), so two instances syncing from each other don't take over
// each other's units.
func (s *Service) UpsertSynced(ctx context.Context, remoteID, id uuid.UUID, in Input) (bool, error) {
	created, changed := false, false

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var unit models.Unit

		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&unit, "id = ?", id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			created, changed = true, true

			return createSyncedTx(tx, remoteID, id, in)
		}

		if err != nil {
			return fmt.Errorf("get unit %s: %w", id, err)
		}

		if unit.SyncRemoteID == nil || *unit.SyncRemoteID != remoteID {
			return ErrNotMirrored
		}

		if unit.StatusRequests, err = loadRequests(tx, id); err != nil {
			return err
		}

		before := unit
		if err := apply(&unit, in); err != nil {
			return err
		}

		fields := Changed(&before, &unit)
		if len(fields) == 0 {
			return nil
		}

		changed = true

		res := tx.Model(&unit).
			Select("*").Omit("id", "created_at", "created_by_id", "sync_remote_id", clause.Associations).
			Updates(&unit)
		if res.Error != nil {
			return mapWriteError(res.Error, fmt.Sprintf("update synced unit %s", id))
		}

		// Sync never loads or sets groups, so they never count as changed here.
		return writeChangedAssociations(tx, &before, &unit, fields, nil)
	})
	if err != nil || !changed {
		return false, err
	}

	unit, err := s.Get(ctx, id)
	if err != nil {
		return true, err
	}

	typ := EventUpdated
	if created {
		typ = EventCreated
	}

	s.events.Publish(Event{Type: typ, ID: id, Unit: unit})

	return true, nil
}

// createSyncedTx creates the mirror of the remote's unit id.
func createSyncedTx(tx *gorm.DB, remoteID, id uuid.UUID, in Input) error {
	unit := models.Unit{ID: id, SyncRemoteID: &remoteID}
	if err := apply(&unit, in); err != nil {
		return err
	}

	if err := tx.Omit(clause.Associations).Create(&unit).Error; err != nil {
		return mapWriteError(err, "create synced unit")
	}

	if err := replaceRequests(tx, id, unit.StatusRequests); err != nil {
		return err
	}

	return recordPosition(tx, &unit, nil)
}

// DeleteSynced deletes the unit mirrored from remoteID with this ID. It
// reports whether there was one.
func (s *Service) DeleteSynced(ctx context.Context, remoteID, id uuid.UUID) (bool, error) {
	res := s.db.WithContext(ctx).Where("id = ? AND sync_remote_id = ?", id, remoteID).Delete(&models.Unit{})
	if res.Error != nil {
		return false, fmt.Errorf("delete synced unit %s: %w", id, res.Error)
	}

	if res.RowsAffected == 0 {
		return false, nil
	}

	s.events.Publish(Event{Type: EventDeleted, ID: id})

	return true, nil
}

// SyncedIDs returns the IDs of the units mirrored from remoteID.
func (s *Service) SyncedIDs(ctx context.Context, remoteID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID

	err := s.db.WithContext(ctx).Model(&models.Unit{}).Where("sync_remote_id = ?", remoteID).Pluck("id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("list units synced from %s: %w", remoteID, err)
	}

	return ids, nil
}
