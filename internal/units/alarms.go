package units

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nilswitt.dev/tmd-units/internal/database"
	"nilswitt.dev/tmd-units/internal/models"
)

// Alarm limits.
const (
	MaxAlarmTitleLength       = 200
	MaxAlarmAddressLength     = 500
	MaxAlarmDetailsLength     = 10000
	MaxAlarmReferenceIDLength = 128
)

// ErrInvalidAlarm means an alarm breaks one of the rules of AlarmInput.
var ErrInvalidAlarm = fmt.Errorf("alarms need a latitude between -90 and 90, a longitude between -180 and 180 and a title of 1 to %d characters; the address may have up to %d characters, the reference ID up to %d and the details up to %d, all without control characters (the details may have line breaks and tabs)",
	MaxAlarmTitleLength, MaxAlarmAddressLength, MaxAlarmReferenceIDLength, MaxAlarmDetailsLength)

// AlarmInput is an alarm as sent to a unit. Address, Details and ReferenceID
// are optional; blank ones count as missing.
type AlarmInput struct {
	Latitude    float64
	Longitude   float64
	Title       string
	Address     *string
	Details     *string
	ReferenceID *string
	// Timestamp is when the alarm was raised.
	Timestamp time.Time
}

// RecordAlarm stores an alarm for the unit and reports whether it is new. An
// alarm with the reference ID of one the unit already has replaces that one
// instead (created is then false). Alarms can be sent to mirrored units too:
// they stay on this instance. The returned alarm's Unit has only its ID and
// name.
func (s *Service) RecordAlarm(ctx context.Context, unitID uuid.UUID, in AlarmInput, by *models.User) (*models.UnitAlarm, bool, error) {
	if err := normalizeAlarm(&in); err != nil {
		return nil, false, err
	}

	var alarm models.UnitAlarm

	created := false

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Locking the unit serializes alarms per unit, so two alarms with
		// the same reference ID can't both be inserted.
		unit, err := getUnit(ctx, tx, unitID, " FOR UPDATE")
		if err != nil {
			return err
		}

		if in.ReferenceID != nil {
			alarm, err = database.One[models.UnitAlarm](ctx, tx,
				`SELECT `+alarmColumns+` FROM unit_alarms WHERE unit_id = $1 AND reference_id = $2`, unitID, *in.ReferenceID)
			if err != nil && !errors.Is(err, database.ErrNotFound) {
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

			alarm = models.UnitAlarm{ID: id, UnitID: unitID, CreatedByID: &by.ID, CreatedAt: now}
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
		alarm.Unit = &models.Unit{ID: unit.ID, Name: unit.Name}

		return nil
	})
	if err != nil {
		return nil, false, err
	}

	s.events.Publish(Event{Type: EventAlarm, ID: unitID, Alarm: &alarm})

	return &alarm, created, nil
}

// Alarms returns up to limit of the unit's alarms, newest first. A non-zero
// since leaves out alarms raised before it, a non-zero to those raised after
// it.
func (s *Service) Alarms(ctx context.Context, unitID uuid.UUID, limit int, since, to time.Time) ([]models.UnitAlarm, error) {
	if limit <= 0 || limit > MaxHistoryLimit {
		limit = MaxHistoryLimit
	}

	if err := unitExists(ctx, s.db, unitID); err != nil {
		return nil, err
	}

	where := timeRange(unitID, since, to)

	alarms, err := database.All[models.UnitAlarm](ctx, s.db,
		`SELECT `+alarmColumns+` FROM unit_alarms`+where.SQL()+
			` ORDER BY "timestamp" DESC, id DESC LIMIT `+strconv.Itoa(limit), where.Args()...)
	if err != nil {
		return nil, fmt.Errorf("get alarms of unit %s: %w", unitID, err)
	}

	var ids []uint
	for _, a := range alarms {
		ids = append(ids, setIDs(a.CreatedByID, a.UpdatedByID)...)
	}

	users, err := usersByID(ctx, s.db, ids)
	if err != nil {
		return nil, fmt.Errorf("get alarms of unit %s: %w", unitID, err)
	}

	for i := range alarms {
		alarms[i].CreatedBy, alarms[i].UpdatedBy = users.get(alarms[i].CreatedByID), users.get(alarms[i].UpdatedByID)
	}

	return alarms, nil
}

// saveAlarm inserts the alarm or, when one with its ID exists, overwrites it.
func saveAlarm(ctx context.Context, tx pgx.Tx, a *models.UnitAlarm) error {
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

func normalizeAlarm(in *AlarmInput) error {
	if !validCoordinate(in.Latitude, 90) || !validCoordinate(in.Longitude, 180) {
		return ErrInvalidAlarm
	}

	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || !validAlarmText(in.Title, MaxAlarmTitleLength, false) {
		return ErrInvalidAlarm
	}

	for _, f := range []struct {
		v         **string
		max       int
		multiline bool
	}{
		{&in.Address, MaxAlarmAddressLength, false},
		{&in.Details, MaxAlarmDetailsLength, true},
		{&in.ReferenceID, MaxAlarmReferenceIDLength, false},
	} {
		if *f.v == nil {
			continue
		}

		v := strings.TrimSpace(**f.v)
		if v == "" {
			*f.v = nil
			continue
		}

		if !validAlarmText(v, f.max, f.multiline) {
			return ErrInvalidAlarm
		}

		*f.v = &v
	}

	if in.Timestamp.IsZero() {
		in.Timestamp = time.Now()
	}

	in.Timestamp = in.Timestamp.UTC()

	return nil
}

// validAlarmText reports whether v is valid UTF-8 of at most limit
// characters without control characters, except line breaks and tabs when
// multiline.
func validAlarmText(v string, limit int, multiline bool) bool {
	if !utf8.ValidString(v) || utf8.RuneCountInString(v) > limit {
		return false
	}

	for _, r := range v {
		allowed := multiline && (r == '\n' || r == '\r' || r == '\t')
		if unicode.IsControl(r) && !allowed {
			return false
		}
	}

	return true
}
