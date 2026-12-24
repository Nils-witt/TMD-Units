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

// SaveNotification stores the notification in, normalized already, for the
// unit and reports whether it is new. One that repeats a notification the
// unit already has, by kind and reference ID (and timestamp, if the kind is
// repeatable), replaces it instead (created is then false). The returned
// notification's Unit has only its ID and name.
func (s *UnitStore) SaveNotification(ctx context.Context, unitID uuid.UUID, in domain.NotificationInput, by *domain.User) (*domain.UnitNotification, bool, error) {
	var n domain.UnitNotification

	created := false

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Locking the unit serializes notifications per unit, so two with the
		// same reference ID can't both be inserted.
		unit, err := getUnit(ctx, tx, unitID, " FOR UPDATE")
		if err != nil {
			return err
		}

		if n, err = repeatedNotification(ctx, tx, unitID, &in); err != nil {
			return fmt.Errorf("get notification of unit %s: %w", unitID, err)
		}

		// PostgreSQL keeps microseconds: the notification returned here has to
		// match the one read back later, on systems whose clock has nanoseconds.
		now := time.Now().Truncate(time.Microsecond)

		if n.ID == uuid.Nil {
			id, err := uuid.NewV7()
			if err != nil {
				return fmt.Errorf("generate notification id: %w", err)
			}

			n = domain.UnitNotification{ID: id, UnitID: unitID, Kind: in.Kind, CreatedByID: &by.ID, CreatedAt: now}
			created = true
		}

		n.Latitude, n.Longitude = in.Latitude, in.Longitude
		n.Title, n.Address, n.Details, n.ReferenceID = in.Title, in.Address, in.Details, in.ReferenceID
		n.Changed, n.Timestamp = in.Changed, in.Timestamp
		n.UpdatedByID, n.UpdatedAt = &by.ID, now

		if err := saveNotification(ctx, tx, &n); err != nil {
			return fmt.Errorf("save notification of unit %s: %w", unitID, err)
		}

		users, err := usersByID(ctx, tx, setIDs(n.CreatedByID, n.UpdatedByID))
		if err != nil {
			return fmt.Errorf("get notification %s: %w", n.ID, err)
		}

		n.CreatedBy, n.UpdatedBy = users.get(n.CreatedByID), users.get(n.UpdatedByID)
		n.Unit = &domain.Unit{ID: unit.ID, Name: unit.Name}

		return nil
	})
	if err != nil {
		return nil, false, err
	}

	return &n, created, nil
}

// repeatedNotification returns the unit's notification that in repeats, or a
// zero one if in is new.
func repeatedNotification(ctx context.Context, q Querier, unitID uuid.UUID, in *domain.NotificationInput) (domain.UnitNotification, error) {
	if in.ReferenceID == nil {
		return domain.UnitNotification{}, nil
	}

	where := &Where{}
	where.Add("unit_id = ?", unitID)
	where.Add("kind = ?", in.Kind)
	where.Add("reference_id = ?", *in.ReferenceID)

	if in.Kind.IsRepeatable() {
		where.Add(`"timestamp" = ?`, in.Timestamp)
	}

	n, err := One[domain.UnitNotification](ctx, q,
		`SELECT `+notificationColumns+` FROM unit_notifications`+where.SQL(), where.Args()...)
	if errors.Is(err, ErrNotFound) {
		return domain.UnitNotification{}, nil
	}

	return n, err
}

// Notifications returns the unit's notifications that filter selects, newest
// first.
func (s *UnitStore) Notifications(ctx context.Context, unitID uuid.UUID, filter domain.NotificationFilter) ([]domain.UnitNotification, error) {
	if err := unitExists(ctx, s.db, unitID); err != nil {
		return nil, err
	}

	where := timeRange(unitID, filter.Since, filter.To)
	addKinds(where, filter.Kinds)

	list, err := All[domain.UnitNotification](ctx, s.db,
		`SELECT `+notificationColumns+` FROM unit_notifications`+where.SQL()+
			` ORDER BY "timestamp" DESC, id DESC LIMIT `+strconv.Itoa(filter.Limit), where.Args()...)
	if err != nil {
		return nil, fmt.Errorf("get notifications of unit %s: %w", unitID, err)
	}

	if err := s.loadNotificationUsers(ctx, list); err != nil {
		return nil, fmt.Errorf("get notifications of unit %s: %w", unitID, err)
	}

	return list, nil
}

// NotificationsChangedAfter returns every unit's notifications of kinds, or
// of any kind without them, changed after t, oldest change first. Their Unit
// has only its ID and name.
func (s *UnitStore) NotificationsChangedAfter(ctx context.Context, t time.Time, kinds []domain.NotificationKind) ([]domain.UnitNotification, error) {
	where := &Where{}
	where.Add("updated_at > ?", t)
	addKinds(where, kinds)

	list, err := All[domain.UnitNotification](ctx, s.db,
		`SELECT `+notificationColumns+` FROM unit_notifications`+where.SQL()+` ORDER BY updated_at, id`, where.Args()...)
	if err != nil {
		return nil, fmt.Errorf("get the notifications changed after %s: %w", t, err)
	}

	if err := s.loadNotificationUsers(ctx, list); err != nil {
		return nil, fmt.Errorf("get the notifications changed after %s: %w", t, err)
	}

	names, err := s.unitNames(ctx, list)
	if err != nil {
		return nil, fmt.Errorf("get the notifications changed after %s: %w", t, err)
	}

	for i := range list {
		list[i].Unit = &domain.Unit{ID: list[i].UnitID, Name: names[list[i].UnitID]}
	}

	return list, nil
}

func addKinds(where *Where, kinds []domain.NotificationKind) {
	if len(kinds) > 0 {
		where.Add("kind = ANY(?)", kinds)
	}
}

func (s *UnitStore) unitNames(ctx context.Context, list []domain.UnitNotification) (map[uuid.UUID]string, error) {
	ids := make([]uuid.UUID, len(list))
	for i := range list {
		ids[i] = list[i].UnitID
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

func (s *UnitStore) loadNotificationUsers(ctx context.Context, list []domain.UnitNotification) error {
	var ids []uint
	for i := range list {
		ids = append(ids, setIDs(list[i].CreatedByID, list[i].UpdatedByID)...)
	}

	users, err := usersByID(ctx, s.db, ids)
	if err != nil {
		return err
	}

	for i := range list {
		list[i].CreatedBy, list[i].UpdatedBy = users.get(list[i].CreatedByID), users.get(list[i].UpdatedByID)
	}

	return nil
}

// saveNotification inserts the notification or, when one with its ID exists, overwrites it.
func saveNotification(ctx context.Context, tx pgx.Tx, n *domain.UnitNotification) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO unit_notifications (`+notificationColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		ON CONFLICT (id) DO UPDATE SET latitude = EXCLUDED.latitude, longitude = EXCLUDED.longitude,
			title = EXCLUDED.title, address = EXCLUDED.address, details = EXCLUDED.details,
			reference_id = EXCLUDED.reference_id, changed = EXCLUDED.changed, "timestamp" = EXCLUDED."timestamp",
			updated_at = EXCLUDED.updated_at, updated_by_id = EXCLUDED.updated_by_id`,
		n.ID, n.UnitID, n.Kind, n.Latitude, n.Longitude, n.Title, n.Address, n.Details, n.ReferenceID, n.Changed, n.Timestamp,
		n.CreatedAt, n.UpdatedAt, n.CreatedByID, n.UpdatedByID)

	return err
}
