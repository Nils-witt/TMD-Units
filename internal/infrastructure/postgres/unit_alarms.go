package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nilswitt.dev/tmd-units/internal/domain"
)

// SaveAlarm stores the alarm in, normalized already, for the unit and
// reports whether it is new. An alarm with the reference ID of one the unit
// already has replaces that one instead (created is then false). The
// returned alarm's Unit has only its ID and name.
func (s *UnitStore) SaveAlarm(ctx context.Context, unitID uuid.UUID, in domain.AlarmInput, by *domain.User) (*domain.UnitAlarm, bool, error) {
	var alarm domain.UnitAlarm

	created := false

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Locking the unit serializes alarms per unit, so two alarms with
		// the same reference ID can't both be inserted.
		unit, err := getUnit(ctx, tx, unitID, " FOR UPDATE")
		if err != nil {
			return err
		}

		if in.ReferenceID != nil {
			alarm, err = One[domain.UnitAlarm](ctx, tx,
				`SELECT `+alarmColumns+` FROM unit_alarms WHERE unit_id = $1 AND reference_id = $2`, unitID, *in.ReferenceID)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return fmt.Errorf("get alarm of unit %s: %w", unitID, err)
			}
		}

		// PostgreSQL keeps microseconds: the alarm returned here has to match
		// the one read back later, on systems whose clock has nanoseconds.
		now := time.Now().Truncate(time.Microsecond)

		if alarm.ID == uuid.Nil {
			id, err := uuid.NewV7()
			if err != nil {
				return fmt.Errorf("generate alarm id: %w", err)
			}

			alarm = domain.UnitAlarm{ID: id, UnitID: unitID, CreatedByID: &by.ID, CreatedAt: now}
			created = true
		}

		alarm.Latitude, alarm.Longitude = in.Latitude, in.Longitude
		alarm.Title, alarm.Address, alarm.Details, alarm.ReferenceID = in.Title, in.Address, in.Details, in.ReferenceID
		alarm.Timestamp = in.Timestamp
		alarm.UpdatedByID, alarm.UpdatedAt = &by.ID, now

		if err := saveAlarm(ctx, tx, &alarm); err != nil {
			return fmt.Errorf("save alarm of unit %s: %w", unitID, err)
		}

		users, err := usersByID(ctx, tx, setIDs(alarm.CreatedByID, alarm.UpdatedByID))
		if err != nil {
			return fmt.Errorf("get alarm %s: %w", alarm.ID, err)
		}

		alarm.CreatedBy, alarm.UpdatedBy = users.get(alarm.CreatedByID), users.get(alarm.UpdatedByID)
		alarm.Unit = &domain.Unit{ID: unit.ID, Name: unit.Name}

		return nil
	})
	if err != nil {
		return nil, false, err
	}

	return &alarm, created, nil
}

// Alarms returns up to limit of the unit's alarms, newest first, raised
// between the non-zero ones of since and to.
func (s *UnitStore) Alarms(ctx context.Context, unitID uuid.UUID, limit int, since, to time.Time) ([]domain.UnitAlarm, error) {
	if err := unitExists(ctx, s.db, unitID); err != nil {
		return nil, err
	}

	where := timeRange(unitID, since, to)

	alarms, err := All[domain.UnitAlarm](ctx, s.db,
		`SELECT `+alarmColumns+` FROM unit_alarms`+where.SQL()+
			` ORDER BY "timestamp" DESC, id DESC LIMIT `+strconv.Itoa(limit), where.Args()...)
	if err != nil {
		return nil, fmt.Errorf("get alarms of unit %s: %w", unitID, err)
	}

	if err := s.loadAlarmUsers(ctx, alarms); err != nil {
		return nil, fmt.Errorf("get alarms of unit %s: %w", unitID, err)
	}

	return alarms, nil
}

// AlarmsChangedAfter returns every unit's alarms changed after t, oldest
// change first. Their Unit has only its ID and name.
func (s *UnitStore) AlarmsChangedAfter(ctx context.Context, t time.Time) ([]domain.UnitAlarm, error) {
	alarms, err := All[domain.UnitAlarm](ctx, s.db,
		`SELECT `+alarmColumns+` FROM unit_alarms WHERE updated_at > $1 ORDER BY updated_at, id`, t)
	if err != nil {
		return nil, fmt.Errorf("get the alarms changed after %s: %w", t, err)
	}

	if err := s.loadAlarmUsers(ctx, alarms); err != nil {
		return nil, fmt.Errorf("get the alarms changed after %s: %w", t, err)
	}

	names, err := s.unitNames(ctx, alarms)
	if err != nil {
		return nil, fmt.Errorf("get the alarms changed after %s: %w", t, err)
	}

	for i := range alarms {
		alarms[i].Unit = &domain.Unit{ID: alarms[i].UnitID, Name: names[alarms[i].UnitID]}
	}

	return alarms, nil
}

func (s *UnitStore) unitNames(ctx context.Context, alarms []domain.UnitAlarm) (map[uuid.UUID]string, error) {
	ids := make([]uuid.UUID, len(alarms))
	for i := range alarms {
		ids[i] = alarms[i].UnitID
	}

	type unitName struct {
		ID   uuid.UUID `db:"id"`
		Name string    `db:"name"`
	}

	rows, err := All[unitName](ctx, s.db, `SELECT id, name FROM units WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}

	out := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Name
	}

	return out, nil
}

func (s *UnitStore) loadAlarmUsers(ctx context.Context, alarms []domain.UnitAlarm) error {
	var ids []uint
	for i := range alarms {
		ids = append(ids, setIDs(alarms[i].CreatedByID, alarms[i].UpdatedByID)...)
	}

	users, err := usersByID(ctx, s.db, ids)
	if err != nil {
		return err
	}

	for i := range alarms {
		alarms[i].CreatedBy, alarms[i].UpdatedBy = users.get(alarms[i].CreatedByID), users.get(alarms[i].UpdatedByID)
	}

	return nil
}

// saveAlarm inserts the alarm or, when one with its ID exists, overwrites it.
func saveAlarm(ctx context.Context, tx pgx.Tx, a *domain.UnitAlarm) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO unit_alarms (`+alarmColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		ON CONFLICT (id) DO UPDATE SET latitude = EXCLUDED.latitude, longitude = EXCLUDED.longitude,
			title = EXCLUDED.title, address = EXCLUDED.address, details = EXCLUDED.details,
			reference_id = EXCLUDED.reference_id, "timestamp" = EXCLUDED."timestamp",
			updated_at = EXCLUDED.updated_at, updated_by_id = EXCLUDED.updated_by_id`,
		a.ID, a.UnitID, a.Latitude, a.Longitude, a.Title, a.Address, a.Details, a.ReferenceID, a.Timestamp,
		a.CreatedAt, a.UpdatedAt, a.CreatedByID, a.UpdatedByID)

	return err
}
