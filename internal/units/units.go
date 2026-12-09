// Package units stores the units, their positions, FMS status, requests and
// alarms, and streams their changes.
package units

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// Input limits.
const (
	MaxNameLength             = 64
	MaxTacticalNamePartLength = 32
	// MaxHistoryLimit caps how many position history entries History returns.
	MaxHistoryLimit = 1000
	// MinStatus and MaxStatus bound the FMS status codes.
	MinStatus = 0
	MaxStatus = 9
)

// Errors returned by the Service.
var (
	ErrUnitNotFound        = errors.New("unit not found")
	ErrNameTaken           = errors.New("unit name is already taken")
	ErrInvalidName         = fmt.Errorf("unit name must be 1 to %d characters", MaxNameLength)
	ErrInvalidPosition     = errors.New("latitude must be between -90 and 90, longitude between -180 and 180, height finite, accuracy and speed finite and not negative, and course at least 0 and below 360")
	ErrInvalidSymbol       = errors.New("symbol components must be IDs of lowercase letters, digits and dashes")
	ErrInvalidTacticalName = fmt.Errorf("tactical name parts must be at most %d characters without control characters", MaxTacticalNamePartLength)
	ErrGroupNotFound       = errors.New("group not found")
	ErrInvalidStatus       = fmt.Errorf("status must be an FMS status from %d to %d", MinStatus, MaxStatus)
	ErrInvalidRequest      = errors.New("status requests must have distinct codes of 0, 5 or 9")
	// ErrRequestNotFound means the unit has no request of that code.
	ErrRequestNotFound = errors.New("the unit has no status request of this code")
	// ErrUnitSynced means the unit is mirrored from another instance, where
	// alone it can be changed.
	ErrUnitSynced = errors.New("unit is synced from another instance and can only be changed there")
	// ErrNotMirrored means a synced unit's ID belongs to a local unit or one
	// mirrored from another remote, which sync leaves alone.
	ErrNotMirrored = errors.New("a unit with this id exists but is not mirrored from this remote")
)

// symbolIDPattern matches the component IDs of @taktische-zeichen/core. The
// server doesn't know the catalog itself; the web UI only offers valid IDs.
var symbolIDPattern = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// Position is a unit's last known location.
type Position struct {
	Latitude  float64
	Longitude float64
	// Height is nil when unknown.
	Height *float64
	// Accuracy is the horizontal accuracy radius in meters, nil when unknown.
	Accuracy *float64
	// Speed is meters per second, nil when unknown.
	Speed *float64
	// Course is degrees clockwise from true north, nil when unknown.
	Course    *float64
	Timestamp time.Time
}

// Status is a unit's FMS status as reported at Timestamp.
type Status struct {
	Code      int
	Timestamp time.Time
}

// StatusRequest is a unit's latest report of an FMS status that asks for
// attention instead of changing its status (see IsRequestCode). It is
// pending while AcknowledgedAt is nil.
type StatusRequest struct {
	Code           int
	Timestamp      time.Time
	AcknowledgedAt *time.Time
	// AcknowledgedBy is the username of whoever acknowledged it.
	AcknowledgedBy *string
}

// IsRequestCode reports whether code is an FMS status that is recorded as a
// request, leaving the unit's status as it was: 0 (urgent request to talk),
// 5 (request to talk) and 9 (foreign registration).
func IsRequestCode(code int) bool {
	return code == 0 || code == 5 || code == 9
}

// Input holds the editable fields of a unit. A nil Position, Status, Symbol
// or TacticalName clears it, as does a Symbol or TacticalName without any parts.
type Input struct {
	Name         string
	Position     *Position
	Status       *Status
	Symbol       *domain.UnitSymbol
	TacticalName *domain.TacticalName
	// Attributes are the unit's free attributes; nil or empty clears them.
	Attributes []domain.UnitAttribute
	// StatusRequests are the unit's status requests, at most one per code.
	StatusRequests []StatusRequest
	// GroupIDs are the groups the unit is assigned to; duplicates are
	// ignored. Update keeps the unit's groups when it is nil.
	GroupIDs []uint
}

// Service reads and changes units.
type Service struct {
	db     *pgxpool.Pool
	events *Broker
}

// NewService returns a Service on db.
func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db, events: NewBroker()}
}

// Subscribe streams every successful create, update and delete; see
// Broker.Subscribe.
func (s *Service) Subscribe() (<-chan Event, func()) {
	return s.events.Subscribe()
}

// List returns all units, ordered by name.
func (s *Service) List(ctx context.Context) ([]domain.Unit, error) {
	units, err := postgres.All[domain.Unit](ctx, s.db, `SELECT `+unitColumns+` FROM units ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list units: %w", err)
	}

	if err := loadRelations(ctx, s.db, units); err != nil {
		return nil, fmt.Errorf("list units: %w", err)
	}

	return units, nil
}

// Get returns the unit with id, or ErrUnitNotFound.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*domain.Unit, error) {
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

// Create stores a new unit made by by.
func (s *Service) Create(ctx context.Context, in Input, by *domain.User) (*domain.Unit, error) {
	var unit *domain.Unit

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error

		unit, err = createTx(ctx, tx, in, by)

		return err
	})
	if err != nil {
		return nil, err
	}

	unit.CreatedBy, unit.UpdatedBy = by, by
	s.events.Publish(Event{Type: EventCreated, ID: unit.ID, Unit: unit})

	return unit, nil
}

// createTx creates a unit from in within tx.
func createTx(ctx context.Context, tx pgx.Tx, in Input, by *domain.User) (*domain.Unit, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("generate unit id: %w", err)
	}

	unit := &domain.Unit{ID: id, CreatedByID: &by.ID, UpdatedByID: &by.ID}
	if err := apply(unit, in); err != nil {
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

// Update replaces the unit's editable fields with in, except the position,
// the status and the status requests, which only SetPosition, SetStatus and
// AcknowledgeRequest change; in.Position, in.Status and in.StatusRequests are
// ignored. A nil in.GroupIDs
// keeps the unit's groups. It also returns which fields changed (see
// Changed).
func (s *Service) Update(ctx context.Context, id uuid.UUID, in Input, by *domain.User) (*domain.Unit, []Field, error) {
	return s.Patch(ctx, id, func(cur *Input) {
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
func (s *Service) SetPosition(ctx context.Context, id uuid.UUID, p *Position, by *domain.User) (*domain.Unit, error) {
	unit, _, err := s.Patch(ctx, id, func(in *Input) { in.Position = p }, by)
	return unit, err
}

// SetStatus sets the unit's FMS status, or clears it when st is nil. Setting
// the current status again changes nothing, even with a newer timestamp, so
// repeated reports send no event.
//
// A request code (see IsRequestCode) keeps the status and replaces the
// unit's request of that code instead, pending again even if the old one was
// acknowledged. Only a repeat with the same timestamp changes nothing.
func (s *Service) SetStatus(ctx context.Context, id uuid.UUID, st *Status, by *domain.User) (*domain.Unit, error) {
	unit, _, err := s.Patch(ctx, id, func(in *Input) {
		if st != nil && IsRequestCode(st.Code) {
			ts := st.Timestamp.UTC()

			requests := make([]StatusRequest, 0, len(in.StatusRequests)+1)
			for _, r := range in.StatusRequests {
				if r.Code != st.Code {
					requests = append(requests, r)
				} else if r.Timestamp.Equal(ts) {
					return
				}
			}

			requests = append(requests, StatusRequest{Code: st.Code, Timestamp: ts})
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
// that request is ErrRequestNotFound; one mirrored from another instance is
// ErrUnitSynced, as it can only be acknowledged there.
func (s *Service) AcknowledgeRequest(ctx context.Context, id uuid.UUID, code int, by *domain.User) (*domain.Unit, error) {
	found := false

	unit, _, err := s.Patch(ctx, id, func(in *Input) {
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
		return nil, ErrRequestNotFound
	}

	return unit, nil
}

// Patch updates the unit like Update, with the input patch makes of the
// unit's current fields. It runs under the row lock, so concurrent patches of
// different fields don't overwrite each other. A patch that changes nothing
// writes nothing: the unit keeps its updated_at and updated_by, and no event
// is published.
func (s *Service) Patch(ctx context.Context, id uuid.UUID, patch func(*Input), by *domain.User) (*domain.Unit, []Field, error) {
	var changed []Field

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error

		changed, err = patchTx(ctx, tx, id, patch, by)

		return err
	})
	if err != nil {
		return nil, nil, err
	}

	updated, err := s.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}

	if len(changed) > 0 {
		s.events.Publish(Event{Type: EventUpdated, ID: id, Unit: updated})
	}

	return updated, changed, nil
}

// patchTx applies patch to the unit within tx (see Patch) and returns which
// fields changed.
func patchTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, patch func(*Input), by *domain.User) ([]Field, error) {
	unit, err := lockLocalUnit(ctx, tx, id)
	if err != nil {
		return nil, err
	}

	before := unit
	in := inputOf(&unit)
	patch(&in)

	if err := apply(&unit, in); err != nil {
		return nil, err
	}
	// Only look the groups up when they change: positions are patched
	// far more often than groups.
	if !slices.Equal(groupIDs(unit.Groups), normalizeGroupIDs(in.GroupIDs)) {
		if unit.Groups, err = findGroups(ctx, tx, in.GroupIDs); err != nil {
			return nil, err
		}
	}

	changed := Changed(&before, &unit)
	// Nothing to write: leave updated_at and updated_by alone and don't
	// wake up every event stream.
	if len(changed) == 0 {
		return nil, nil
	}

	unit.UpdatedByID = &by.ID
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
		return unit, ErrUnitSynced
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
func writeChangedAssociations(ctx context.Context, tx pgx.Tx, before, unit *domain.Unit, changed []Field, by *domain.User) error {
	if slices.Contains(changed, FieldGroups) {
		if err := replaceGroups(ctx, tx, unit.ID, unit.Groups); err != nil {
			return err
		}
	}

	if slices.Contains(changed, FieldStatusRequests) {
		if err := replaceRequests(ctx, tx, unit.ID, unit.StatusRequests); err != nil {
			return err
		}
	}

	if samePosition(before, unit) {
		return nil
	}

	return recordPosition(ctx, tx, unit, by)
}

// Delete removes the unit and returns it as it was. Units synced from another
// instance can't be deleted (ErrUnitSynced).
func (s *Service) Delete(ctx context.Context, id uuid.UUID) (*domain.Unit, error) {
	unit, err := postgres.One[domain.Unit](ctx, s.db,
		`DELETE FROM units WHERE id = $1 AND sync_remote_id IS NULL RETURNING `+unitColumns, id)
	if err != nil && !errors.Is(err, postgres.ErrNotFound) {
		return nil, fmt.Errorf("delete unit %s: %w", id, err)
	}

	if err != nil {
		if _, err := s.Get(ctx, id); err != nil {
			return nil, err
		}

		return nil, ErrUnitSynced
	}

	s.events.Publish(Event{Type: EventDeleted, ID: id})

	return &unit, nil
}

// Field names an editable field of a unit.
type Field string

// Editable fields.
const (
	FieldName     Field = "name"
	FieldPosition Field = "position"
	FieldStatus   Field = "status"
	// FieldStatusRequests is set by sync only: requests change through
	// SetStatus and AcknowledgeRequest, which leave no audit entry for it.
	FieldStatusRequests Field = "statusRequests"
	FieldSymbol         Field = "symbol"
	FieldTacticalName   Field = "tacticalName"
	FieldGroups         Field = "groups"
	FieldAttributes     Field = "attributes"
)

// Changed returns the editable fields that differ between a and b.
func Changed(a, b *domain.Unit) []Field {
	var changed []Field
	if a.Name != b.Name {
		changed = append(changed, FieldName)
	}

	if !samePosition(a, b) {
		changed = append(changed, FieldPosition)
	}

	if !sameStatus(a, b) {
		changed = append(changed, FieldStatus)
	}

	if !sameRequests(a.StatusRequests, b.StatusRequests) {
		changed = append(changed, FieldStatusRequests)
	}

	if !equalPtr(a.Symbol, b.Symbol) {
		changed = append(changed, FieldSymbol)
	}

	if !equalPtr(a.TacticalName, b.TacticalName) {
		changed = append(changed, FieldTacticalName)
	}

	if !slices.Equal(groupIDs(a.Groups), groupIDs(b.Groups)) {
		changed = append(changed, FieldGroups)
	}

	if !sameAttributes(a.Attributes, b.Attributes) {
		changed = append(changed, FieldAttributes)
	}

	return changed
}

// History returns up to limit entries of the unit's position history, newest
// measurement first. A non-zero since leaves out positions measured before it,
// a non-zero to those measured after it.
func (s *Service) History(ctx context.Context, id uuid.UUID, limit int, since, to time.Time) ([]domain.UnitPosition, error) {
	if limit <= 0 || limit > MaxHistoryLimit {
		limit = MaxHistoryLimit
	}

	if err := unitExists(ctx, s.db, id); err != nil {
		return nil, err
	}

	where := timeRange(id, since, to)

	history, err := postgres.All[domain.UnitPosition](ctx, s.db,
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
			deleted, err := s.deleteHistoryBefore(ctx, time.Now().Add(-retention))
			if err != nil {
				slog.Error("cleanup position history", "err", err)
			} else if deleted > 0 {
				slog.Info("cleaned up position history", "deleted", deleted)
			}
		}
	}
}

// deleteHistoryBefore deletes the position history entries measured before
// cutoff, except each unit's newest one, and returns how many it deleted.
func (s *Service) deleteHistoryBefore(ctx context.Context, cutoff time.Time) (int64, error) {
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

// samePosition reports whether a and b have the same position, including its
// timestamp, or both have none.
func samePosition(a, b *domain.Unit) bool {
	if a.HasPosition() != b.HasPosition() {
		return false
	}

	if !a.HasPosition() {
		return true
	}

	return *a.Latitude == *b.Latitude && *a.Longitude == *b.Longitude &&
		equalPtr(a.Height, b.Height) && equalPtr(a.Accuracy, b.Accuracy) &&
		equalPtr(a.Speed, b.Speed) && equalPtr(a.Course, b.Course) &&
		a.PositionTimestamp.Equal(*b.PositionTimestamp)
}

// sameStatus reports whether a and b have the same status, including its
// timestamp, or both have none.
func sameStatus(a, b *domain.Unit) bool {
	if !equalPtr(a.Status, b.Status) {
		return false
	}

	return a.StatusTimestamp == b.StatusTimestamp ||
		(a.StatusTimestamp != nil && b.StatusTimestamp != nil && a.StatusTimestamp.Equal(*b.StatusTimestamp))
}

// sameRequests reports whether a and b, both sorted by code, hold the same
// requests.
func sameRequests(a, b []domain.UnitStatusRequest) bool {
	return slices.EqualFunc(a, b, func(x, y domain.UnitStatusRequest) bool {
		return x.Code == y.Code && x.Timestamp.Equal(y.Timestamp) &&
			equalTime(x.AcknowledgedAt, y.AcknowledgedAt) && equalPtr(x.AcknowledgedBy, y.AcknowledgedBy)
	})
}

func equalTime(a, b *time.Time) bool {
	return a == b || (a != nil && b != nil && a.Equal(*b))
}

func equalPtr[T comparable](a, b *T) bool {
	return a == b || (a != nil && b != nil && *a == *b)
}

// groupIDs returns the IDs of groups, sorted; it is never nil.
func groupIDs(groups []domain.Group) []uint {
	ids := make([]uint, len(groups))
	for i, g := range groups {
		ids[i] = g.ID
	}

	slices.Sort(ids)

	return ids
}

// normalizeGroupIDs returns ids sorted and without duplicates; it is never
// nil.
func normalizeGroupIDs(ids []uint) []uint {
	out := slices.Clone(ids)
	if out == nil {
		out = []uint{}
	}

	slices.Sort(out)

	return slices.Compact(out)
}

// findGroups returns the groups with the given IDs by name, or
// ErrGroupNotFound if one doesn't exist.
func findGroups(ctx context.Context, tx pgx.Tx, ids []uint) ([]domain.Group, error) {
	ids = normalizeGroupIDs(ids)
	if len(ids) == 0 {
		return nil, nil
	}

	groups, err := postgres.All[domain.Group](ctx, tx, `SELECT `+groupColumns+` FROM groups WHERE id = ANY($1) ORDER BY name`, ids)
	if err != nil {
		return nil, fmt.Errorf("find groups: %w", err)
	}

	if len(groups) != len(ids) {
		return nil, ErrGroupNotFound
	}

	return groups, nil
}

// loadGroups returns the groups the unit is assigned to, by name.
func loadGroups(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]domain.Group, error) {
	groups, err := postgres.All[domain.Group](ctx, tx, `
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

	_, err := tx.Exec(ctx, `INSERT INTO unit_groups (unit_id, group_id) SELECT $1, unnest($2::bigint[])`, id, groupIDs(groups))
	if err != nil {
		return fmt.Errorf("assign groups to unit %s: %w", id, err)
	}

	return nil
}

// loadRequests returns the unit's status requests, by code.
func loadRequests(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]domain.UnitStatusRequest, error) {
	requests, err := postgres.All[domain.UnitStatusRequest](ctx, tx,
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
func timeRange(id uuid.UUID, since, to time.Time) *postgres.Where {
	where := &postgres.Where{}
	where.Add("unit_id = ?", id)

	if !since.IsZero() {
		where.Add(`"timestamp" >= ?`, since)
	}

	if !to.IsZero() {
		where.Add(`"timestamp" <= ?`, to)
	}

	return where
}

// inputOf returns the unit's editable fields.
func inputOf(unit *domain.Unit) Input {
	in := Input{
		Name: unit.Name, Symbol: unit.Symbol, TacticalName: unit.TacticalName,
		Attributes: unit.Attributes, GroupIDs: groupIDs(unit.Groups),
	}
	if unit.Status != nil && unit.StatusTimestamp != nil {
		in.Status = &Status{Code: *unit.Status, Timestamp: *unit.StatusTimestamp}
	}

	for _, r := range unit.StatusRequests {
		in.StatusRequests = append(in.StatusRequests, StatusRequest{
			Code: r.Code, Timestamp: r.Timestamp, AcknowledgedAt: r.AcknowledgedAt, AcknowledgedBy: r.AcknowledgedBy,
		})
	}

	if unit.HasPosition() {
		in.Position = &Position{
			Latitude:  *unit.Latitude,
			Longitude: *unit.Longitude,
			Height:    unit.Height,
			Accuracy:  unit.Accuracy,
			Speed:     unit.Speed,
			Course:    unit.Course,
			Timestamp: *unit.PositionTimestamp,
		}
	}

	return in
}

// apply validates in and copies it onto unit.
func apply(unit *domain.Unit, in Input) error {
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameLength {
		return ErrInvalidName
	}

	unit.Name = name

	symbol, err := normalizeSymbol(in.Symbol)
	if err != nil {
		return err
	}

	unit.Symbol = symbol

	tacticalName, err := normalizeTacticalName(in.TacticalName)
	if err != nil {
		return err
	}

	unit.TacticalName = tacticalName

	attributes, err := normalizeAttributes(in.Attributes)
	if err != nil {
		return err
	}

	unit.Attributes = attributes

	if err := applyStatus(unit, in.Status); err != nil {
		return err
	}

	requests, err := normalizeRequests(unit.ID, in.StatusRequests)
	if err != nil {
		return err
	}

	unit.StatusRequests = requests

	return applyPosition(unit, in.Position)
}

// applyStatus validates st and sets it on unit; nil clears the status.
func applyStatus(unit *domain.Unit, st *Status) error {
	if st == nil {
		unit.Status, unit.StatusTimestamp = nil, nil
		return nil
	}

	if st.Code < MinStatus || st.Code > MaxStatus {
		return ErrInvalidStatus
	}

	code, ts := st.Code, st.Timestamp.UTC()
	unit.Status, unit.StatusTimestamp = &code, &ts

	return nil
}

// applyPosition validates pos and sets it on unit; nil clears the position.
func applyPosition(unit *domain.Unit, pos *Position) error {
	if pos == nil {
		unit.Latitude, unit.Longitude, unit.Height, unit.Accuracy, unit.Speed, unit.Course, unit.PositionTimestamp = nil, nil, nil, nil, nil, nil, nil
		return nil
	}

	p := *pos
	if !validCoordinate(p.Latitude, 90) || !validCoordinate(p.Longitude, 180) ||
		(p.Height != nil && !validCoordinate(*p.Height, math.MaxFloat64)) ||
		!validNonNegative(p.Accuracy) || !validNonNegative(p.Speed) ||
		(p.Course != nil && !(*p.Course >= 0 && *p.Course < 360)) {
		return ErrInvalidPosition
	}

	ts := p.Timestamp.UTC()
	unit.Latitude, unit.Longitude, unit.Height, unit.Accuracy, unit.Speed, unit.Course, unit.PositionTimestamp =
		&p.Latitude, &p.Longitude, p.Height, p.Accuracy, p.Speed, p.Course, &ts

	return nil
}

// normalizeRequests validates in and returns it as the unit's rows, sorted by
// code. It always returns a new slice, so the unit's old rows stay intact for
// Changed.
func normalizeRequests(unitID uuid.UUID, in []StatusRequest) ([]domain.UnitStatusRequest, error) {
	out := make([]domain.UnitStatusRequest, 0, len(in))
	for _, r := range in {
		if !IsRequestCode(r.Code) {
			return nil, ErrInvalidRequest
		}

		row := domain.UnitStatusRequest{UnitID: unitID, Code: r.Code, Timestamp: r.Timestamp.UTC(), AcknowledgedBy: r.AcknowledgedBy}
		if r.AcknowledgedAt != nil {
			at := r.AcknowledgedAt.UTC()
			row.AcknowledgedAt = &at
		}

		out = append(out, row)
	}

	slices.SortFunc(out, func(a, b domain.UnitStatusRequest) int { return a.Code - b.Code })

	for i := 1; i < len(out); i++ {
		if out[i].Code == out[i-1].Code {
			return nil, ErrInvalidRequest
		}
	}

	return out, nil
}

// normalizeSymbol validates s and returns a trimmed copy, or nil when it has
// no components.
func normalizeSymbol(s *domain.UnitSymbol) (*domain.UnitSymbol, error) {
	if s == nil {
		return nil, nil
	}

	out := *s
	empty := true

	for _, f := range out.Fields() {
		*f = strings.TrimSpace(*f)
		if *f == "" {
			continue
		}

		if !symbolIDPattern.MatchString(*f) {
			return nil, ErrInvalidSymbol
		}

		empty = false
	}

	if empty {
		return nil, nil
	}

	return &out, nil
}

// normalizeTacticalName validates n and returns a trimmed copy, or nil when it
// has no parts.
func normalizeTacticalName(n *domain.TacticalName) (*domain.TacticalName, error) {
	if n == nil {
		return nil, nil
	}

	out := *n
	empty := true

	for _, f := range out.Fields() {
		*f = strings.TrimSpace(*f)
		if *f == "" {
			continue
		}

		if utf8.RuneCountInString(*f) > MaxTacticalNamePartLength || strings.ContainsFunc(*f, unicode.IsControl) {
			return nil, ErrInvalidTacticalName
		}

		empty = false
	}

	if empty {
		return nil, nil
	}

	return &out, nil
}

func validCoordinate(v, limit float64) bool {
	return !math.IsNaN(v) && v >= -limit && v <= limit
}

// validNonNegative reports whether v is unknown (nil) or finite and not
// negative.
func validNonNegative(v *float64) bool {
	return v == nil || (*v >= 0 && *v <= math.MaxFloat64)
}

func mapWriteError(err error, op string) error {
	if postgres.IsUniqueViolation(err) {
		return ErrNameTaken
	}

	return fmt.Errorf("%s: %w", op, err)
}
