package units_test

import (
	"crypto/rand"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"nilswitt.dev/tmd-units/internal/domain"
)

func TestNotify(t *testing.T) {
	t.Parallel()

	s, user, db := newDBService(t)
	ctx := t.Context()

	unit, err := s.Create(ctx, domain.UnitInput{Name: rand.Text()[:8] + "-alarm"}, user)
	if err != nil {
		t.Fatal(err)
	}

	other, err := s.Create(ctx, domain.UnitInput{Name: rand.Text()[:8] + "-alarm"}, user)
	if err != nil {
		t.Fatal(err)
	}

	events, unsubscribe := s.Subscribe()
	defer unsubscribe()

	t0 := time.Now().UTC().Truncate(time.Second)

	first, created, err := s.Notify(ctx, unit.ID, domain.NotificationInput{Kind: domain.NotificationAlarm, Latitude: new(50.0), Longitude: new(7.0), Title: new("Brand"), ReferenceID: new("E-1"), Timestamp: t0}, user)
	if err != nil || !created {
		t.Fatalf("first alarm: created = %v, err = %v", created, err)
	}

	if first.Unit == nil || first.Unit.Name != unit.Name || first.CreatedBy == nil || first.CreatedBy.ID != user.ID {
		t.Errorf("first alarm = %+v, want unit name and creator", first)
	}

	select {
	case ev := <-events:
		if ev.Type != domain.EventNotification || ev.ID != unit.ID || ev.Notification == nil || ev.Notification.ID != first.ID {
			t.Errorf("event = %+v, want alarm event for the unit", ev)
		}
	default:
		t.Error("alarm published no event")
	}

	updated, created, err := s.Notify(ctx, unit.ID, domain.NotificationInput{Kind: domain.NotificationAlarm, Latitude: new(51.0), Longitude: new(8.0), Title: new("Brand 2"), ReferenceID: new("E-1"), Details: new("mehr"), Timestamp: t0.Add(time.Minute)}, user)
	if err != nil || created {
		t.Fatalf("resent alarm: created = %v, err = %v; want update", created, err)
	}

	if updated.ID != first.ID || *updated.Title != "Brand 2" || *updated.Latitude != 51 || updated.Details == nil || !updated.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("updated alarm = %+v, want the first one changed", updated)
	}

	// The same reference ID on another unit, and alarms without one, are new.
	if _, created, err := s.Notify(ctx, other.ID, domain.NotificationInput{Kind: domain.NotificationAlarm, Latitude: new(50.0), Longitude: new(7.0), Title: new("Brand"), ReferenceID: new("E-1")}, user); err != nil || !created {
		t.Errorf("other unit: created = %v, err = %v; want new", created, err)
	}

	for range 2 {
		if _, created, err := s.Notify(ctx, unit.ID, domain.NotificationInput{Kind: domain.NotificationAlarm, Latitude: new(50.0), Longitude: new(7.0), Title: new("ohne Referenz"), Timestamp: t0.Add(-time.Hour)}, user); err != nil || !created {
			t.Errorf("without reference: created = %v, err = %v; want new", created, err)
		}
	}

	alarms, err := s.Notifications(ctx, unit.ID, domain.NotificationFilter{})
	if err != nil {
		t.Fatal(err)
	}

	if len(alarms) != 3 || alarms[0].ID != first.ID {
		t.Fatalf("got %d alarms (first %v), want 3 with the updated one first", len(alarms), alarms[0].ID)
	}

	if recent, err := s.Notifications(ctx, unit.ID, domain.NotificationFilter{Since: t0}); err != nil || len(recent) != 1 {
		t.Errorf("since t0: got %d alarms, err = %v; want 1", len(recent), err)
	}

	if _, _, err := s.Notify(ctx, uuid.New(), domain.NotificationInput{Kind: domain.NotificationAlarm, Latitude: new(50.0), Longitude: new(7.0), Title: new("x")}, user); !errors.Is(err, domain.ErrUnitNotFound) {
		t.Errorf("unknown unit: err = %v, want domain.ErrUnitNotFound", err)
	}

	if _, err := s.Notifications(ctx, uuid.New(), domain.NotificationFilter{}); !errors.Is(err, domain.ErrUnitNotFound) {
		t.Errorf("unknown unit list: err = %v, want domain.ErrUnitNotFound", err)
	}

	if _, err := s.Delete(ctx, unit.ID); err != nil {
		t.Fatal(err)
	}

	var left int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM unit_notifications WHERE unit_id = $1`, unit.ID).Scan(&left); err != nil || left != 0 {
		t.Errorf("after delete: %d alarms left, err = %v; want 0", left, err)
	}
}

// TestNotify_Kinds follows one mission: each kind keeps its own notification,
// and only updates add up.
func TestNotify_Kinds(t *testing.T) {
	t.Parallel()

	s, user, _ := newDBService(t)
	ctx := t.Context()

	unit, err := s.Create(ctx, domain.UnitInput{Name: rand.Text()[:8] + "-kinds"}, user)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	// With nanoseconds, which PostgreSQL drops: resending must still match.
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)

	alarm := domain.NotificationInput{
		Kind: domain.NotificationAlarm, Latitude: new(50.0), Longitude: new(7.0), Title: new("Brand"),
		ReferenceID: new("E-1"), Timestamp: t0,
	}
	update := domain.NotificationInput{
		Kind: domain.NotificationMissionUpdate, Title: new("Brand 3"), Address: new("Hauptstr. 1"), ReferenceID: new("E-1"),
		Changed: []domain.NotificationField{domain.NotificationFieldType, domain.NotificationFieldAddress}, Timestamp: t0.Add(time.Minute),
	}
	secondUpdate := update
	secondUpdate.Timestamp = t0.Add(2 * time.Minute)
	abort := domain.NotificationInput{Kind: domain.NotificationMissionAbort, ReferenceID: new("E-1"), Timestamp: t0.Add(3 * time.Minute)}
	laterAbort := abort
	laterAbort.Timestamp = t0.Add(4 * time.Minute)

	for _, step := range []struct {
		name        string
		in          domain.NotificationInput
		wantCreated bool
	}{
		{"alarm", alarm, true},
		{"update", update, true},
		{"resent update", update, false},
		{"second update", secondUpdate, true},
		{"abort", abort, true},
		{"later abort", laterAbort, false},
		{"resent alarm", alarm, false},
	} {
		if _, created, err := s.Notify(ctx, unit.ID, step.in, user); err != nil || created != step.wantCreated {
			t.Fatalf("%s: created = %t, err = %v; want created = %t", step.name, created, err, step.wantCreated)
		}
	}

	kindsOf := func(list []domain.UnitNotification) []domain.NotificationKind {
		var out []domain.NotificationKind

		for i := range list {
			if list[i].UnitID == unit.ID {
				out = append(out, list[i].Kind)
			}
		}

		return out
	}

	all, err := s.Notifications(ctx, unit.ID, domain.NotificationFilter{})
	if err != nil {
		t.Fatal(err)
	}

	if want := []domain.NotificationKind{
		domain.NotificationMissionAbort, domain.NotificationMissionUpdate, domain.NotificationMissionUpdate, domain.NotificationAlarm,
	}; !slices.Equal(kindsOf(all), want) {
		t.Fatalf("history = %v, want %v", kindsOf(all), want)
	}

	if u := all[1]; u.Latitude != nil || !slices.Equal(u.Changed, []domain.NotificationField{domain.NotificationFieldAddress, domain.NotificationFieldType}) {
		t.Errorf("update = %+v, want no position and the changed fields", u)
	}

	if a := all[0]; a.Title != nil || len(a.Changed) != 0 {
		t.Errorf("abort = %+v, want no title and nothing changed", a)
	}

	missionKinds := []domain.NotificationKind{domain.NotificationMissionUpdate, domain.NotificationMissionAbort}

	some, err := s.Notifications(ctx, unit.ID, domain.NotificationFilter{Kinds: missionKinds})
	if err != nil || len(some) != 3 {
		t.Errorf("filtered history = %v, err = %v; want the 3 that are no alarm", kindsOf(some), err)
	}

	// Oldest change first: the abort was resent after both updates.
	changed, err := s.NotificationsChangedAfter(ctx, start.Add(-time.Second), missionKinds)
	if err != nil {
		t.Fatal(err)
	}

	if want := []domain.NotificationKind{
		domain.NotificationMissionUpdate, domain.NotificationMissionUpdate, domain.NotificationMissionAbort,
	}; !slices.Equal(kindsOf(changed), want) {
		t.Errorf("changed = %v, want %v", kindsOf(changed), want)
	}
}
