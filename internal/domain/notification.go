package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Notification limits.
const (
	MaxNotificationTitleLength       = 200
	MaxNotificationAddressLength     = 500
	MaxNotificationDetailsLength     = 10000
	MaxNotificationReferenceIDLength = 128
)

// ErrInvalidNotification means a notification breaks one of the rules of its
// kind; the errors wrapping it say which.
var ErrInvalidNotification = errors.New("invalid notification")

// NotificationKind is what a notification tells the unit.
type NotificationKind string

// Notification kinds. A new one needs its rules in NotificationKind.rules.
const (
	// NotificationAlarm sends the unit to a mission.
	NotificationAlarm NotificationKind = "alarm"
	// NotificationMissionUpdate tells how the mission is now, and what of it
	// changed.
	NotificationMissionUpdate NotificationKind = "mission_update"
	// NotificationMissionAbort calls the unit off its mission.
	NotificationMissionAbort NotificationKind = "mission_abort"
)

// notificationRules are what a kind demands beyond the limits of every
// notification.
type notificationRules struct {
	needsTitle, needsPosition, needsReference bool
	// hasChanged: the notification names what changed, at least one field.
	hasChanged bool
	// isRepeatable: a unit gets several with one reference ID, told apart by
	// their timestamps. Any other kind keeps one per reference ID.
	isRepeatable bool
}

func (k NotificationKind) rules() (notificationRules, bool) {
	switch k {
	case NotificationAlarm:
		return notificationRules{needsTitle: true, needsPosition: true}, true
	case NotificationMissionUpdate:
		return notificationRules{needsTitle: true, needsReference: true, hasChanged: true, isRepeatable: true}, true
	case NotificationMissionAbort:
		return notificationRules{needsReference: true}, true
	default:
		return notificationRules{}, false
	}
}

// Valid reports whether k is a known kind.
func (k NotificationKind) Valid() bool {
	_, ok := k.rules()
	return ok
}

// IsRepeatable reports whether a unit gets several notifications of the kind
// with the same reference ID, told apart by their timestamps.
func (k NotificationKind) IsRepeatable() bool {
	rules, _ := k.rules()
	return rules.isRepeatable
}

// NotificationField is a part of a mission that an update changed.
type NotificationField string

// Notification fields. The mission's type is the title.
const (
	NotificationFieldType     NotificationField = "type"
	NotificationFieldAddress  NotificationField = "address"
	NotificationFieldPosition NotificationField = "position"
	NotificationFieldDetails  NotificationField = "details"
)

func (f NotificationField) valid() bool {
	switch f {
	case NotificationFieldType, NotificationFieldAddress, NotificationFieldPosition, NotificationFieldDetails:
		return true
	default:
		return false
	}
}

// NotificationInput is a notification as sent to a unit. The kind decides
// which fields it needs; blank texts count as missing.
type NotificationInput struct {
	Kind NotificationKind
	// Latitude and Longitude are both set or both nil.
	Latitude    *float64
	Longitude   *float64
	Title       *string
	Address     *string
	Details     *string
	ReferenceID *string
	// Changed are the fields a NotificationMissionUpdate changed.
	Changed []NotificationField
	// Timestamp is when the alarm was raised, or the mission changed.
	Timestamp time.Time
}

// NotificationFilter selects notifications of a unit.
type NotificationFilter struct {
	// Kinds are the kinds to return; none means every kind.
	Kinds []NotificationKind
	Limit int
	// Since and To, unless zero, bound the timestamps, both inclusive.
	Since, To time.Time
}

// NormalizeNotification validates the notification by the rules of its kind
// and trims its texts; blank texts become nil, Changed is sorted without
// duplicates, and a zero Timestamp becomes now.
func NormalizeNotification(in *NotificationInput) error {
	rules, ok := in.Kind.rules()
	if !ok {
		return fmt.Errorf("%w: unknown kind %q", ErrInvalidNotification, in.Kind)
	}

	if err := normalizeNotificationTexts(in); err != nil {
		return err
	}

	if err := checkNotificationPosition(in); err != nil {
		return err
	}

	switch {
	case rules.needsTitle && in.Title == nil:
		return fmt.Errorf("%w: %s needs a title", ErrInvalidNotification, in.Kind)
	case rules.needsPosition && in.Latitude == nil:
		return fmt.Errorf("%w: %s needs a latitude and a longitude", ErrInvalidNotification, in.Kind)
	case rules.needsReference && in.ReferenceID == nil:
		return fmt.Errorf("%w: %s needs the mission's reference ID", ErrInvalidNotification, in.Kind)
	}

	if err := normalizeChanged(in, rules.hasChanged); err != nil {
		return err
	}

	if in.Timestamp.IsZero() {
		in.Timestamp = time.Now()
	}

	// PostgreSQL keeps microseconds, and a resent update is found by its
	// timestamp.
	in.Timestamp = in.Timestamp.UTC().Truncate(time.Microsecond)

	return nil
}

func normalizeNotificationTexts(in *NotificationInput) error {
	for _, f := range []struct {
		name        string
		v           **string
		max         int
		isMultiline bool
	}{
		{"title", &in.Title, MaxNotificationTitleLength, false},
		{"address", &in.Address, MaxNotificationAddressLength, false},
		{"details", &in.Details, MaxNotificationDetailsLength, true},
		{"reference ID", &in.ReferenceID, MaxNotificationReferenceIDLength, false},
	} {
		if *f.v == nil {
			continue
		}

		v := strings.TrimSpace(**f.v)
		if v == "" {
			*f.v = nil
			continue
		}

		if !validNotificationText(v, f.max, f.isMultiline) {
			return fmt.Errorf("%w: the %s may have up to %d characters and no control characters (the details may have line breaks and tabs)",
				ErrInvalidNotification, f.name, f.max)
		}

		*f.v = &v
	}

	return nil
}

func checkNotificationPosition(in *NotificationInput) error {
	if in.Latitude == nil && in.Longitude == nil {
		return nil
	}

	if in.Latitude == nil || in.Longitude == nil || !validCoordinate(*in.Latitude, 90) || !validCoordinate(*in.Longitude, 180) {
		return fmt.Errorf("%w: a position is a latitude between -90 and 90 and a longitude between -180 and 180", ErrInvalidNotification)
	}

	return nil
}

func normalizeChanged(in *NotificationInput, isNeeded bool) error {
	if isNeeded != (len(in.Changed) > 0) {
		if isNeeded {
			return fmt.Errorf("%w: %s needs to name what changed", ErrInvalidNotification, in.Kind)
		}

		return fmt.Errorf("%w: %s can't name changed fields", ErrInvalidNotification, in.Kind)
	}

	for _, f := range in.Changed {
		if !f.valid() {
			return fmt.Errorf("%w: unknown changed field %q", ErrInvalidNotification, f)
		}
	}

	// Never nil: the column is NOT NULL, and the API answers with a list.
	in.Changed = append([]NotificationField{}, in.Changed...)
	slices.Sort(in.Changed)
	in.Changed = slices.Compact(in.Changed)

	return nil
}

// validNotificationText reports whether v is valid UTF-8 of at most limit
// characters without control characters, except line breaks and tabs when
// isMultiline.
func validNotificationText(v string, limit int, isMultiline bool) bool {
	if !utf8.ValidString(v) || utf8.RuneCountInString(v) > limit {
		return false
	}

	for _, r := range v {
		allowed := isMultiline && (r == '\n' || r == '\r' || r == '\t')
		if unicode.IsControl(r) && !allowed {
			return false
		}
	}

	return true
}
