package domain

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Limits of a unit's fields.
const (
	MaxNameLength             = 64
	MaxTacticalNamePartLength = 32
	// MaxHistoryLimit caps how many position history entries History returns.
	MaxHistoryLimit = 1000
	// MinStatus and MaxStatus bound the FMS status codes.
	MinStatus = 0
	MaxStatus = 9
)

// Errors of the unit rules, and of the stores and use cases that apply them.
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

// UnitInput holds the editable fields of a unit. A nil Position, Status, Symbol
// or TacticalName clears it, as does a Symbol or TacticalName without any parts.
type UnitInput struct {
	Name         string
	Position     *Position
	Status       *Status
	Symbol       *UnitSymbol
	TacticalName *TacticalName
	// Attributes are the unit's free attributes; nil or empty clears them.
	Attributes []UnitAttribute
	// StatusRequests are the unit's status requests, at most one per code.
	StatusRequests []StatusRequest
	// GroupIDs are the groups the unit is assigned to; duplicates are
	// ignored. Update keeps the unit's groups when it is nil.
	GroupIDs []uint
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
func Changed(a, b *Unit) []Field {
	var changed []Field
	if a.Name != b.Name {
		changed = append(changed, FieldName)
	}

	if !SamePosition(a, b) {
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

	if !slices.Equal(GroupIDs(a.Groups), GroupIDs(b.Groups)) {
		changed = append(changed, FieldGroups)
	}

	if !sameAttributes(a.Attributes, b.Attributes) {
		changed = append(changed, FieldAttributes)
	}

	return changed
}

// SamePosition reports whether a and b have the same position, including its
// timestamp, or both have none.
func SamePosition(a, b *Unit) bool {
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
func sameStatus(a, b *Unit) bool {
	if !equalPtr(a.Status, b.Status) {
		return false
	}

	return a.StatusTimestamp == b.StatusTimestamp ||
		(a.StatusTimestamp != nil && b.StatusTimestamp != nil && a.StatusTimestamp.Equal(*b.StatusTimestamp))
}

// sameRequests reports whether a and b, both sorted by code, hold the same
// requests.
func sameRequests(a, b []UnitStatusRequest) bool {
	return slices.EqualFunc(a, b, func(x, y UnitStatusRequest) bool {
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

// GroupIDs returns the IDs of groups, sorted; it is never nil.
func GroupIDs(groups []Group) []uint {
	ids := make([]uint, len(groups))
	for i, g := range groups {
		ids[i] = g.ID
	}

	slices.Sort(ids)

	return ids
}

// NormalizeGroupIDs returns ids sorted and without duplicates; it is never
// nil.
func NormalizeGroupIDs(ids []uint) []uint {
	out := slices.Clone(ids)
	if out == nil {
		out = []uint{}
	}

	slices.Sort(out)

	return slices.Compact(out)
}

// Input returns the unit's editable fields.
func (unit *Unit) Input() UnitInput {
	in := UnitInput{
		Name: unit.Name, Symbol: unit.Symbol, TacticalName: unit.TacticalName,
		Attributes: unit.Attributes, GroupIDs: GroupIDs(unit.Groups),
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

// Apply validates in and copies it onto unit.
func (unit *Unit) Apply(in UnitInput) error {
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
func applyStatus(unit *Unit, st *Status) error {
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
func applyPosition(unit *Unit, pos *Position) error {
	if pos == nil {
		unit.Latitude, unit.Longitude, unit.Height, unit.Accuracy, unit.Speed, unit.Course, unit.PositionTimestamp = nil, nil, nil, nil, nil, nil, nil
		return nil
	}

	p := *pos
	if err := ValidatePosition(p); err != nil {
		return err
	}

	ts := p.Timestamp.UTC()
	unit.Latitude, unit.Longitude, unit.Height, unit.Accuracy, unit.Speed, unit.Course, unit.PositionTimestamp =
		&p.Latitude, &p.Longitude, p.Height, p.Accuracy, p.Speed, p.Course, &ts

	return nil
}

// ValidatePosition reports ErrInvalidPosition unless p's coordinates and
// measurements are in range.
func ValidatePosition(p Position) error {
	if !validCoordinate(p.Latitude, 90) || !validCoordinate(p.Longitude, 180) ||
		(p.Height != nil && !validCoordinate(*p.Height, math.MaxFloat64)) ||
		!validNonNegative(p.Accuracy) || !validNonNegative(p.Speed) ||
		(p.Course != nil && !(*p.Course >= 0 && *p.Course < 360)) {
		return ErrInvalidPosition
	}

	return nil
}

// normalizeRequests validates in and returns it as the unit's rows, sorted by
// code. It always returns a new slice, so the unit's old rows stay intact for
// Changed.
func normalizeRequests(unitID uuid.UUID, in []StatusRequest) ([]UnitStatusRequest, error) {
	out := make([]UnitStatusRequest, 0, len(in))
	for _, r := range in {
		if !IsRequestCode(r.Code) {
			return nil, ErrInvalidRequest
		}

		row := UnitStatusRequest{UnitID: unitID, Code: r.Code, Timestamp: r.Timestamp.UTC(), AcknowledgedBy: r.AcknowledgedBy}
		if r.AcknowledgedAt != nil {
			at := r.AcknowledgedAt.UTC()
			row.AcknowledgedAt = &at
		}

		out = append(out, row)
	}

	slices.SortFunc(out, func(a, b UnitStatusRequest) int { return a.Code - b.Code })

	for i := 1; i < len(out); i++ {
		if out[i].Code == out[i-1].Code {
			return nil, ErrInvalidRequest
		}
	}

	return out, nil
}

// normalizeSymbol validates s and returns a trimmed copy, or nil when it has
// no components.
func normalizeSymbol(s *UnitSymbol) (*UnitSymbol, error) {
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
func normalizeTacticalName(n *TacticalName) (*TacticalName, error) {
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
