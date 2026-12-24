package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"nilswitt.dev/tmd-units/internal/domain"
)

// UnitStore keeps the units, their groups, status requests, position history
// and notifications. Each change runs in one transaction, and the use case's patch
// runs under the unit's row lock.
type UnitStore struct {
	db *pgxpool.Pool
}

// NewUnitStore returns a UnitStore on db.
func NewUnitStore(db *pgxpool.Pool) *UnitStore {
	return &UnitStore{db: db}
}

// List returns all units with their relations, ordered by name.
func (s *UnitStore) List(ctx context.Context) ([]domain.Unit, error) {
	units, err := All[domain.Unit](ctx, s.db, `SELECT `+unitColumns+` FROM units ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list units: %w", err)
	}

	if err := loadRelations(ctx, s.db, units); err != nil {
		return nil, fmt.Errorf("list units: %w", err)
	}

	return units, nil
}

// Get returns the unit with id and its relations, or domain.ErrUnitNotFound.
func (s *UnitStore) Get(ctx context.Context, id uuid.UUID) (*domain.Unit, error) {
	unit, err := getUnit(ctx, s.db, id, "")
	if err != nil {
		return nil, err
	}

	units := []domain.Unit{unit}
	if err := loadRelations(ctx, s.db, units); err != nil {
		return nil, fmt.Errorf("get unit %s: %w", id, err)
	}

	return &units[0], nil
}

// Create stores a new unit made from in by by. The returned unit has its
// groups, but not the other relations.
func (s *UnitStore) Create(ctx context.Context, in domain.UnitInput, by *domain.User) (*domain.Unit, error) {
	var unit *domain.Unit

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error

		unit, err = createTx(ctx, tx, in, by)

		return err
	})
	if err != nil {
		return nil, err
	}

	return unit, nil
}

// Patch applies patch to the input of the local unit with id under its row
// lock and writes what changed, by by. It returns the changed fields; when
// there are none, it writes nothing. Mirrored units are domain.ErrUnitSynced.
func (s *UnitStore) Patch(ctx context.Context, id uuid.UUID, patch func(*domain.UnitInput), by *domain.User) ([]domain.Field, error) {
	var changed []domain.Field

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error

		changed, err = patchTx(ctx, tx, id, patch, by)

		return err
	})
	if err != nil {
		return nil, err
	}

	return changed, nil
}

// Delete removes the local unit with id and returns it as it was. A mirrored
// unit is domain.ErrUnitSynced.
func (s *UnitStore) Delete(ctx context.Context, id uuid.UUID) (*domain.Unit, error) {
	unit, err := One[domain.Unit](ctx, s.db,
		`DELETE FROM units WHERE id = $1 AND sync_remote_id IS NULL RETURNING `+unitColumns, id)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("delete unit %s: %w", id, err)
	}

	if err != nil {
		if _, err := s.Get(ctx, id); err != nil {
			return nil, err
		}

		return nil, domain.ErrUnitSynced
	}

	return &unit, nil
}

// History returns up to limit entries of the unit's position history, newest
// measurement first, measured between the non-zero ones of since and to.
func (s *UnitStore) History(ctx context.Context, id uuid.UUID, limit int, since, to time.Time) ([]domain.UnitPosition, error) {
	if err := unitExists(ctx, s.db, id); err != nil {
		return nil, err
	}

	where := timeRange(id, since, to)

	history, err := All[domain.UnitPosition](ctx, s.db,
		`SELECT `+positionColumns+` FROM unit_positions`+where.SQL()+
			` ORDER BY "timestamp" DESC, id DESC LIMIT `+strconv.Itoa(limit), where.Args()...)
	if err != nil {
		return nil, fmt.Errorf("get position history of unit %s: %w", id, err)
	}

	ids := make([]uint, 0, len(history))
	for _, p := range history {
		ids = append(ids, setIDs(p.RecordedByID)...)
	}

	users, err := usersByID(ctx, s.db, ids)
	if err != nil {
		return nil, fmt.Errorf("get position history of unit %s: %w", id, err)
	}

	for i := range history {
		history[i].RecordedBy = users.get(history[i].RecordedByID)
	}

	return history, nil
}

// PositionsAt returns each unit's newest position history entry measured at
// or before at, ordered by unit; units without one are left out. RecordedBy
// is not loaded.
func (s *UnitStore) PositionsAt(ctx context.Context, at time.Time) ([]domain.UnitPosition, error) {
	// One index lookup per unit (idx_unit_positions_unit_timestamp) instead of
	// sorting every entry up to at.
	positions, err := All[domain.UnitPosition](ctx, s.db, `
		SELECT p.* FROM units u
		CROSS JOIN LATERAL (
			SELECT `+positionColumns+` FROM unit_positions
			WHERE unit_id = u.id AND "timestamp" <= $1
			ORDER BY "timestamp" DESC, id DESC
			LIMIT 1
		) p
		ORDER BY p.unit_id`, at)
	if err != nil {
		return nil, fmt.Errorf("get unit positions at %s: %w", at.Format(time.RFC3339), err)
	}

	return positions, nil
}

// DeleteHistoryBefore deletes the position history entries measured before
// cutoff, except each unit's newest one, and returns how many it deleted.
func (s *UnitStore) DeleteHistoryBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := s.db.Exec(ctx, `
		DELETE FROM unit_positions
		WHERE "timestamp" < $1
			AND id NOT IN (
				SELECT DISTINCT ON (unit_id) id FROM unit_positions
				ORDER BY unit_id, "timestamp" DESC, id DESC
			)`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete position history: %w", err)
	}

	return tag.RowsAffected(), nil
}

// createTx creates a unit from in within tx.
func createTx(ctx context.Context, tx pgx.Tx, in domain.UnitInput, by *domain.User) (*domain.Unit, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("generate unit id: %w", err)
	}

	unit := &domain.Unit{ID: id, CreatedByID: &by.ID, UpdatedByID: &by.ID}
	if err := unit.Apply(in); err != nil {
		return nil, err
	}

	groups, err := findGroups(ctx, tx, in.GroupIDs)
	if err != nil {
		return nil, err
	}

	if err := insertUnit(ctx, tx, unit); err != nil {
		return nil, mapWriteError(err, "create unit")
	}

	if err := replaceGroups(ctx, tx, unit.ID, groups); err != nil {
		return nil, err
	}

	if err := replaceRequests(ctx, tx, unit.ID, unit.StatusRequests); err != nil {
		return nil, err
	}

	unit.Groups = groups
	if err := recordPosition(ctx, tx, unit, by); err != nil {
		return nil, err
	}

	return unit, nil
}

// patchTx applies patch to the unit within tx (see Patch) and returns which
// fields changed.
func patchTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, patch func(*domain.UnitInput), by *domain.User) ([]domain.Field, error) {
	unit, err := lockLocalUnit(ctx, tx, id)
	if err != nil {
		return nil, err
	}

	before := unit
	in := unit.Input()
	patch(&in)

	if err := unit.Apply(in); err != nil {
		return nil, err
	}
	// Only look the groups up when they change: positions are patched
	// far more often than groups.
	if !slices.Equal(domain.GroupIDs(unit.Groups), domain.NormalizeGroupIDs(in.GroupIDs)) {
		if unit.Groups, err = findGroups(ctx, tx, in.GroupIDs); err != nil {
			return nil, err
		}
	}

	changed := domain.Changed(&before, &unit)
	// Nothing to write: leave updated_at and updated_by alone and don't
	// wake up every event stream.
	if len(changed) == 0 {
		return nil, nil
	}

	// Tracking apps report as the user who created their key, who may have
	// been deleted since.
	unit.UpdatedByID = nil
	if by != nil {
		unit.UpdatedByID = &by.ID
	}

	if err := updateUnit(ctx, tx, &unit); err != nil {
		return nil, mapWriteError(err, fmt.Sprintf("update unit %s", id))
	}

	if err := writeChangedAssociations(ctx, tx, &before, &unit, changed, by); err != nil {
		return nil, err
	}

	return changed, nil
}

// lockLocalUnit loads the unit with its groups and requests, locking its row
// so concurrent updates can't both miss a position change. Mirrored units
// are refused: only their remote changes them.
func lockLocalUnit(ctx context.Context, tx pgx.Tx, id uuid.UUID) (domain.Unit, error) {
	unit, err := getUnit(ctx, tx, id, " FOR UPDATE")
	if err != nil {
		return unit, err
	}

	if unit.SyncRemoteID != nil {
		return unit, domain.ErrUnitSynced
	}

	if unit.Groups, err = loadGroups(ctx, tx, id); err != nil {
		return unit, err
	}

	if unit.StatusRequests, err = loadRequests(ctx, tx, id); err != nil {
		return unit, err
	}

	return unit, nil
}

// writeChangedAssociations writes what lives outside the units row: the
// groups and requests when they changed, and a history entry when the
// position moved.
func writeChangedAssociations(ctx context.Context, tx pgx.Tx, before, unit *domain.Unit, changed []domain.Field, by *domain.User) error {
	if slices.Contains(changed, domain.FieldGroups) {
		if err := replaceGroups(ctx, tx, unit.ID, unit.Groups); err != nil {
			return err
		}
	}

	if slices.Contains(changed, domain.FieldStatusRequests) {
		if err := replaceRequests(ctx, tx, unit.ID, unit.StatusRequests); err != nil {
			return err
		}
	}

	if domain.SamePosition(before, unit) {
		return nil
	}

	return recordPosition(ctx, tx, unit, by)
}

// InsertHistoryPosition adds p to the local unit's position history unless
// it already has a position measured at that time: apps resend reports
// whose answer they missed. A mirrored unit is domain.ErrUnitSynced.
func (s *UnitStore) InsertHistoryPosition(ctx context.Context, unitID uuid.UUID, p domain.Position, by *domain.User) error {
	var recordedBy *uint
	if by != nil {
		recordedBy = &by.ID
	}

	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// The share lock keeps the unit from being deleted or taken over by
		// sync meanwhile; concurrent duplicates are harmless.
		unit, err := getUnit(ctx, tx, unitID, " FOR SHARE")
		if err != nil {
			return err
		}

		if unit.SyncRemoteID != nil {
			return domain.ErrUnitSynced
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO unit_positions (unit_id, latitude, longitude, height, accuracy, speed, course, "timestamp", created_at, recorded_by_id)
			SELECT $1, $2, $3, $4, $5, $6, $7, $8, now(), $9
			WHERE NOT EXISTS (SELECT 1 FROM unit_positions WHERE unit_id = $1 AND "timestamp" = $8)`,
			unitID, p.Latitude, p.Longitude, p.Height, p.Accuracy, p.Speed, p.Course, p.Timestamp.UTC(), recordedBy)
		if err != nil {
			return fmt.Errorf("record position of unit %s: %w", unitID, err)
		}

		return nil
	})
}

// recordPosition appends the unit's current position, if it has one, to its
// history. by is nil for positions synced from another instance.
func recordPosition(ctx context.Context, tx pgx.Tx, unit *domain.Unit, by *domain.User) error {
	if !unit.HasPosition() {
		return nil
	}

	var recordedBy *uint
	if by != nil {
		recordedBy = &by.ID
	}

	_, err := tx.Exec(ctx, `
		INSERT INTO unit_positions (unit_id, latitude, longitude, height, accuracy, speed, course, "timestamp", created_at, recorded_by_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now(), $9)`,
		unit.ID, *unit.Latitude, *unit.Longitude, unit.Height, unit.Accuracy, unit.Speed, unit.Course,
		*unit.PositionTimestamp, recordedBy)
	if err != nil {
		return fmt.Errorf("record position of unit %s: %w", unit.ID, err)
	}

	return nil
}

// findGroups returns the groups with the given IDs by name, or
// domain.ErrGroupNotFound if one doesn't exist.
func findGroups(ctx context.Context, tx pgx.Tx, ids []uint) ([]domain.Group, error) {
	ids = domain.NormalizeGroupIDs(ids)
	if len(ids) == 0 {
		return nil, nil
	}

	groups, err := All[domain.Group](ctx, tx, `SELECT `+groupColumns+` FROM groups WHERE id = ANY($1) ORDER BY name`, ids)
	if err != nil {
		return nil, fmt.Errorf("find groups: %w", err)
	}

	if len(groups) != len(ids) {
		return nil, domain.ErrGroupNotFound
	}

	return groups, nil
}

// loadGroups returns the groups the unit is assigned to, by name.
func loadGroups(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]domain.Group, error) {
	groups, err := All[domain.Group](ctx, tx, `
		SELECT g.id, g.name, g.created_at, g.updated_at
		FROM groups g JOIN unit_groups ug ON ug.group_id = g.id
		WHERE ug.unit_id = $1 ORDER BY g.name`, id)
	if err != nil {
		return nil, fmt.Errorf("get groups of unit %s: %w", id, err)
	}

	return groups, nil
}

// replaceGroups assigns the unit to exactly the given groups.
func replaceGroups(ctx context.Context, tx pgx.Tx, id uuid.UUID, groups []domain.Group) error {
	if _, err := tx.Exec(ctx, `DELETE FROM unit_groups WHERE unit_id = $1`, id); err != nil {
		return fmt.Errorf("clear groups of unit %s: %w", id, err)
	}

	if len(groups) == 0 {
		return nil
	}

	_, err := tx.Exec(ctx, `INSERT INTO unit_groups (unit_id, group_id) SELECT $1, unnest($2::bigint[])`, id, domain.GroupIDs(groups))
	if err != nil {
		return fmt.Errorf("assign groups to unit %s: %w", id, err)
	}

	return nil
}

// loadRequests returns the unit's status requests, by code.
func loadRequests(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]domain.UnitStatusRequest, error) {
	requests, err := All[domain.UnitStatusRequest](ctx, tx,
		`SELECT `+requestColumns+` FROM unit_status_requests WHERE unit_id = $1 ORDER BY code`, id)
	if err != nil {
		return nil, fmt.Errorf("get status requests of unit %s: %w", id, err)
	}

	return requests, nil
}

// replaceRequests stores exactly the given requests for the unit.
func replaceRequests(ctx context.Context, tx pgx.Tx, id uuid.UUID, requests []domain.UnitStatusRequest) error {
	if _, err := tx.Exec(ctx, `DELETE FROM unit_status_requests WHERE unit_id = $1`, id); err != nil {
		return fmt.Errorf("clear status requests of unit %s: %w", id, err)
	}

	for _, r := range requests {
		_, err := tx.Exec(ctx, `
			INSERT INTO unit_status_requests (unit_id, code, "timestamp", acknowledged_at, acknowledged_by)
			VALUES ($1, $2, $3, $4, $5)`, id, r.Code, r.Timestamp, r.AcknowledgedAt, r.AcknowledgedBy)
		if err != nil {
			return fmt.Errorf("store status requests of unit %s: %w", id, err)
		}
	}

	return nil
}

// timeRange selects the unit's rows whose timestamp lies between the
// non-zero ones of since and to.
func timeRange(id uuid.UUID, since, to time.Time) *Where {
	where := &Where{}
	where.Add("unit_id = ?", id)

	if !since.IsZero() {
		where.Add(`"timestamp" >= ?`, since)
	}

	if !to.IsZero() {
		where.Add(`"timestamp" <= ?`, to)
	}

	return where
}

func mapWriteError(err error, op string) error {
	if IsUniqueViolation(err) {
		return domain.ErrNameTaken
	}

	return fmt.Errorf("%s: %w", op, err)
}
