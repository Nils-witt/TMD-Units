package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nilswitt.dev/tmd-units/internal/domain"
)

// UpsertSynced mirrors a unit of the sync remote remoteID under the same ID:
// it creates the unit or updates it to in, recording position changes in its
// history without a user. It reports whether it created the unit and whether
// anything changed; an unchanged unit is not written. A unit with this ID
// that isn't mirrored from remoteID is left alone (domain.ErrNotMirrored), so
// two instances syncing from each other don't take over each other's units.
func (s *UnitStore) UpsertSynced(ctx context.Context, remoteID, id uuid.UUID, in domain.UnitInput) (created, changed bool, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		unit, err := getUnit(ctx, tx, id, " FOR UPDATE")
		if errors.Is(err, domain.ErrUnitNotFound) {
			created, changed = true, true

			return createSyncedTx(ctx, tx, remoteID, id, in)
		}

		if err != nil {
			return err
		}

		if unit.SyncRemoteID == nil || *unit.SyncRemoteID != remoteID {
			return domain.ErrNotMirrored
		}

		if unit.StatusRequests, err = loadRequests(ctx, tx, id); err != nil {
			return err
		}

		before := unit
		if err := unit.Apply(in); err != nil {
			return err
		}

		fields := domain.Changed(&before, &unit)
		if len(fields) == 0 {
			return nil
		}

		changed = true

		if err := updateUnit(ctx, tx, &unit); err != nil {
			return mapWriteError(err, fmt.Sprintf("update synced unit %s", id))
		}

		// Sync never loads or sets groups, so they never count as changed here.
		return writeChangedAssociations(ctx, tx, &before, &unit, fields, nil)
	})
	if err != nil {
		return false, false, err
	}

	return created, changed, nil
}

// createSyncedTx creates the mirror of the remote's unit id.
func createSyncedTx(ctx context.Context, tx pgx.Tx, remoteID, id uuid.UUID, in domain.UnitInput) error {
	unit := domain.Unit{ID: id, SyncRemoteID: &remoteID}
	if err := unit.Apply(in); err != nil {
		return err
	}

	if err := insertUnit(ctx, tx, &unit); err != nil {
		return mapWriteError(err, "create synced unit")
	}

	if err := replaceRequests(ctx, tx, id, unit.StatusRequests); err != nil {
		return err
	}

	return recordPosition(ctx, tx, &unit, nil)
}

// DeleteSynced deletes the unit mirrored from remoteID with this ID. It
// reports whether there was one.
func (s *UnitStore) DeleteSynced(ctx context.Context, remoteID, id uuid.UUID) (bool, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM units WHERE id = $1 AND sync_remote_id = $2`, id, remoteID)
	if err != nil {
		return false, fmt.Errorf("delete synced unit %s: %w", id, err)
	}

	return tag.RowsAffected() > 0, nil
}

// SyncedIDs returns the IDs of the units mirrored from remoteID.
func (s *UnitStore) SyncedIDs(ctx context.Context, remoteID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := Column[uuid.UUID](ctx, s.db, `SELECT id FROM units WHERE sync_remote_id = $1`, remoteID)
	if err != nil {
		return nil, fmt.Errorf("list units synced from %s: %w", remoteID, err)
	}

	return ids, nil
}
