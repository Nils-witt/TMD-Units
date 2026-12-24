package domain

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

func validAlarm() NotificationInput {
	return NotificationInput{Kind: NotificationAlarm, Latitude: new(50.7), Longitude: new(7.1), Title: new(" Brand ")}
}

func validUpdate() NotificationInput {
	return NotificationInput{
		Kind: NotificationMissionUpdate, Title: new("Brand 3"), ReferenceID: new("E-1"),
		Changed: []NotificationField{NotificationFieldType},
	}
}

func validAbort() NotificationInput {
	return NotificationInput{Kind: NotificationMissionAbort, ReferenceID: new("E-1")}
}

func TestNormalizeNotification(t *testing.T) {
	t.Parallel()

	in := validAlarm()

	in.Address, in.Details, in.ReferenceID = new("  "), new("Zeile 1\nZeile 2\t!"), new(" E-1 ")
	if err := NormalizeNotification(&in); err != nil {
		t.Fatal(err)
	}

	if *in.Title != "Brand" || in.Address != nil || *in.Details != "Zeile 1\nZeile 2\t!" || *in.ReferenceID != "E-1" {
		t.Errorf("got %+v, want trimmed title and reference ID, blank address dropped, details kept", in)
	}

	if in.Timestamp.IsZero() || in.Timestamp.Location() != time.UTC || in.Timestamp.Nanosecond()%1000 != 0 {
		t.Errorf("timestamp = %v, want now in UTC, to the microsecond", in.Timestamp)
	}

	if in.Changed == nil {
		t.Error("changed is nil, want an empty list")
	}
}

func TestNormalizeNotification_SortsChanged(t *testing.T) {
	t.Parallel()

	in := validUpdate()
	sent := []NotificationField{NotificationFieldType, NotificationFieldAddress, NotificationFieldType}
	in.Changed = sent

	if err := NormalizeNotification(&in); err != nil {
		t.Fatal(err)
	}

	if want := []NotificationField{NotificationFieldAddress, NotificationFieldType}; !slices.Equal(in.Changed, want) {
		t.Errorf("changed = %v, want %v", in.Changed, want)
	}

	if sent[0] != NotificationFieldType {
		t.Error("the caller's slice was sorted")
	}
}

func TestNormalizeNotification_Rules(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		valid   func() NotificationInput
		modify  func(*NotificationInput)
		wantErr bool
	}{
		{"alarm without a reference", validAlarm, func(*NotificationInput) {}, false},
		{"latitude out of range", validAlarm, func(in *NotificationInput) { in.Latitude = new(91.0) }, true},
		{"longitude not a number", validAlarm, func(in *NotificationInput) { in.Longitude = new(math.NaN()) }, true},
		{"alarm without a position", validAlarm, func(in *NotificationInput) { in.Latitude, in.Longitude = nil, nil }, true},
		{"blank title", validAlarm, func(in *NotificationInput) { in.Title = new("  ") }, true},
		{"title too long", validAlarm, func(in *NotificationInput) { in.Title = new(strings.Repeat("ä", MaxNotificationTitleLength+1)) }, true},
		{"line break in title", validAlarm, func(in *NotificationInput) { in.Title = new("a\nb") }, true},
		{"line break in address", validAlarm, func(in *NotificationInput) { in.Address = new("a\nb") }, true},
		{"control character in details", validAlarm, func(in *NotificationInput) { in.Details = new("a\x00b") }, true},
		{"reference id too long", validAlarm, func(in *NotificationInput) {
			in.ReferenceID = new(strings.Repeat("x", MaxNotificationReferenceIDLength+1))
		}, true},
		{"alarm with changed fields", validAlarm, func(in *NotificationInput) { in.Changed = []NotificationField{NotificationFieldType} }, true},

		{"update without a position", validUpdate, func(*NotificationInput) {}, false},
		{"update with a position", validUpdate, func(in *NotificationInput) { in.Latitude, in.Longitude = new(50.0), new(7.0) }, false},
		{"update with half a position", validUpdate, func(in *NotificationInput) { in.Latitude = new(50.0) }, true},
		{"update without a reference", validUpdate, func(in *NotificationInput) { in.ReferenceID = nil }, true},
		{"update without a title", validUpdate, func(in *NotificationInput) { in.Title = nil }, true},
		{"update of nothing", validUpdate, func(in *NotificationInput) { in.Changed = nil }, true},
		{"update of an unknown field", validUpdate, func(in *NotificationInput) { in.Changed = []NotificationField{"callee"} }, true},

		{"abort with a reference only", validAbort, func(*NotificationInput) {}, false},
		{"abort with a blank reference", validAbort, func(in *NotificationInput) { in.ReferenceID = new(" ") }, true},

		{"no kind", validAlarm, func(in *NotificationInput) { in.Kind = "" }, true},
		{"unknown kind", validAlarm, func(in *NotificationInput) { in.Kind = "weather" }, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			in := tt.valid()
			tt.modify(&in)

			err := NormalizeNotification(&in)
			if tt.wantErr != errors.Is(err, ErrInvalidNotification) || !tt.wantErr && err != nil {
				t.Errorf("err = %v, want ErrInvalidNotification: %t", err, tt.wantErr)
			}
		})
	}
}
