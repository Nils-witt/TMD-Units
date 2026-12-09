package units

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// The columns of the rows the unit queries scan, in the domain types' field order.
const (
	unitColumns = `id, name, latitude, longitude, height, accuracy, speed, course, position_timestamp,
		status, status_timestamp, symbol, tactical_name, attributes,
		created_at, updated_at, created_by_id, updated_by_id, sync_remote_id`
	userColumns       = `id, username, password_hash, is_admin, oidc_issuer, oidc_subject, created_at, updated_at`
	groupColumns      = `id, name, created_at, updated_at`
	requestColumns    = `unit_id, code, "timestamp", acknowledged_at, acknowledged_by`
	positionColumns   = `id, unit_id, latitude, longitude, height, accuracy, speed, course, "timestamp", created_at, recorded_by_id`
	alarmColumns      = `id, unit_id, latitude, longitude, title, address, details, reference_id, "timestamp", created_at, updated_at, created_by_id, updated_by_id`
	syncRemoteColumns = `id, name, base_url, poll_interval_sec, enabled, last_sync_at, last_sync_status, last_sync_error, created_at, updated_at`
)

// getUnit returns the row of the unit with id, without its relations, or
// ErrUnitNotFound. With FOR UPDATE in lock, the row stays locked until q's
// transaction ends.
func getUnit(ctx context.Context, q postgres.Querier, id uuid.UUID, lock string) (domain.Unit, error) {
	unit, err := postgres.One[domain.Unit](ctx, q, `SELECT `+unitColumns+` FROM units WHERE id = $1`+lock, id)
	if errors.Is(err, postgres.ErrNotFound) {
		return unit, ErrUnitNotFound
	}

	if err != nil {
		return unit, fmt.Errorf("get unit %s: %w", id, err)
	}

	return unit, nil
}

// unitExists checks that the unit exists, so an unknown ID isn't reported
// as an empty history or alarm list.
func unitExists(ctx context.Context, q postgres.Querier, id uuid.UUID) error {
	ok, err := postgres.Exists(ctx, q, `SELECT EXISTS (SELECT 1 FROM units WHERE id = $1)`, id)
	if err != nil {
		return fmt.Errorf("get unit %s: %w", id, err)
	}

	if !ok {
		return ErrUnitNotFound
	}

	return nil
}

// insertUnit stores a new unit's row, setting its timestamps.
func insertUnit(ctx context.Context, tx pgx.Tx, unit *domain.Unit) error {
	unit.CreatedAt = time.Now()
	unit.UpdatedAt = unit.CreatedAt

	_, err := tx.Exec(ctx, `
		INSERT INTO units (`+unitColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $15, $16, $17, $18)`,
		unit.ID, unit.Name, unit.Latitude, unit.Longitude, unit.Height, unit.Accuracy, unit.Speed, unit.Course, unit.PositionTimestamp,
		unit.Status, unit.StatusTimestamp,
		postgres.JSONOrNull(unit.Symbol), postgres.JSONOrNull(unit.TacticalName), postgres.JSONOrNull(unit.Attributes),
		unit.CreatedAt, unit.CreatedByID, unit.UpdatedByID, unit.SyncRemoteID)

	return err
}

// updateUnit writes the unit's editable columns and who changed it, setting
// updated_at. A cleared position is written as NULLs. The creator and the
// sync remote never change.
func updateUnit(ctx context.Context, tx pgx.Tx, unit *domain.Unit) error {
	unit.UpdatedAt = time.Now()

	tag, err := tx.Exec(ctx, `
		UPDATE units SET name = $2, latitude = $3, longitude = $4, height = $5, accuracy = $6, speed = $7, course = $8,
			position_timestamp = $9, status = $10, status_timestamp = $11,
			symbol = $12, tactical_name = $13, attributes = $14, updated_at = $15, updated_by_id = $16
		WHERE id = $1`,
		unit.ID, unit.Name, unit.Latitude, unit.Longitude, unit.Height, unit.Accuracy, unit.Speed, unit.Course,
		unit.PositionTimestamp, unit.Status, unit.StatusTimestamp,
		postgres.JSONOrNull(unit.Symbol), postgres.JSONOrNull(unit.TacticalName), postgres.JSONOrNull(unit.Attributes),
		unit.UpdatedAt, unit.UpdatedByID)
	if err != nil {
		return err
	}

	if tag.RowsAffected() == 0 {
		return ErrUnitNotFound
	}

	return nil
}

// loadRelations fills in the units' creator, last editor, sync remote,
// status requests (by code) and groups (by name), each with one query for
// all units.
func loadRelations(ctx context.Context, q postgres.Querier, units []domain.Unit) error {
	if len(units) == 0 {
		return nil
	}

	ids := make([]uuid.UUID, len(units))
	for i := range units {
		ids[i] = units[i].ID
		units[i].StatusRequests, units[i].Groups = []domain.UnitStatusRequest{}, []domain.Group{}
	}

	if err := loadEditors(ctx, q, units); err != nil {
		return err
	}

	if err := loadSyncRemotes(ctx, q, units); err != nil {
		return err
	}

	index := make(map[uuid.UUID]*domain.Unit, len(units))
	for i := range units {
		index[units[i].ID] = &units[i]
	}

	requests, err := postgres.All[domain.UnitStatusRequest](ctx, q,
		`SELECT `+requestColumns+` FROM unit_status_requests WHERE unit_id = ANY($1) ORDER BY code`, ids)
	if err != nil {
		return fmt.Errorf("load status requests: %w", err)
	}

	for _, r := range requests {
		u := index[r.UnitID]
		u.StatusRequests = append(u.StatusRequests, r)
	}

	type assignment struct {
		UnitID uuid.UUID `db:"unit_id"`
		domain.Group
	}

	groups, err := postgres.All[assignment](ctx, q, `
		SELECT ug.unit_id, g.id, g.name, g.created_at, g.updated_at
		FROM unit_groups ug JOIN groups g ON g.id = ug.group_id
		WHERE ug.unit_id = ANY($1) ORDER BY g.name`, ids)
	if err != nil {
		return fmt.Errorf("load groups: %w", err)
	}

	for _, g := range groups {
		u := index[g.UnitID]
		u.Groups = append(u.Groups, g.Group)
	}

	return nil
}

// loadEditors sets the units' CreatedBy and UpdatedBy.
func loadEditors(ctx context.Context, q postgres.Querier, units []domain.Unit) error {
	var ids []uint
	for _, u := range units {
		ids = append(ids, setIDs(u.CreatedByID, u.UpdatedByID)...)
	}

	users, err := usersByID(ctx, q, ids)
	if err != nil {
		return err
	}

	for i := range units {
		units[i].CreatedBy, units[i].UpdatedBy = users.get(units[i].CreatedByID), users.get(units[i].UpdatedByID)
	}

	return nil
}

// loadSyncRemotes sets the SyncRemote of mirrored units.
func loadSyncRemotes(ctx context.Context, q postgres.Querier, units []domain.Unit) error {
	var ids []uuid.UUID

	for _, u := range units {
		if u.SyncRemoteID != nil {
			ids = append(ids, *u.SyncRemoteID)
		}
	}

	if len(ids) == 0 {
		return nil
	}

	remotes, err := postgres.All[domain.SyncRemote](ctx, q, `SELECT `+syncRemoteColumns+` FROM sync_remotes WHERE id = ANY($1)`, ids)
	if err != nil {
		return fmt.Errorf("load sync remotes: %w", err)
	}

	byID := make(map[uuid.UUID]*domain.SyncRemote, len(remotes))
	for i := range remotes {
		byID[remotes[i].ID] = &remotes[i]
	}

	for i := range units {
		if id := units[i].SyncRemoteID; id != nil {
			units[i].SyncRemote = byID[*id]
		}
	}

	return nil
}

// userIndex maps user IDs to the users loaded for them.
type userIndex map[uint]*domain.User

// get returns the user with *id, or nil for a nil id or an unknown user.
func (x userIndex) get(id *uint) *domain.User {
	if id == nil {
		return nil
	}

	return x[*id]
}

// setIDs returns the IDs that are set, leaving out the nil ones.
func setIDs(ids ...*uint) []uint {
	set := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id != nil {
			set = append(set, *id)
		}
	}

	return set
}

// usersByID loads the users with ids, which may repeat.
func usersByID(ctx context.Context, q postgres.Querier, ids []uint) (userIndex, error) {
	index := userIndex{}
	if len(ids) == 0 {
		return index, nil
	}

	users, err := postgres.All[domain.User](ctx, q, `SELECT `+userColumns+` FROM users WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("load users: %w", err)
	}

	for i := range users {
		index[users[i].ID] = &users[i]
	}

	return index, nil
}
