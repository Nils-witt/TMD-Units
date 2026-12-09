package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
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

// NormalizeAlarm validates the alarm and trims its texts; blank optional
// texts become nil, and a zero Timestamp becomes now.
func NormalizeAlarm(in *AlarmInput) error {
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
