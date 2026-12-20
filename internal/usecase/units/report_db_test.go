package units_test

import (
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
)

func TestReportPosition(t *testing.T) {
	t.Parallel()

	s, user, _ := newDBService(t)
	ctx := t.Context()

	ts := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	in := domain.UnitInput{
		Name:       rand.Text()[:8] + "-report",
		Attributes: []domain.UnitAttribute{attr("Kennzeichen", "text", `"B-RK 1"`), attr("osmand.batt", "number", `99`)},
	}

	unit, err := s.Create(ctx, in, user)
	if err != nil {
		t.Fatal(err)
	}

	events, unsubscribe := s.Subscribe()
	defer unsubscribe()

	pos := &domain.Position{Latitude: 52.5, Longitude: 13.4, Timestamp: ts}
	attrs := []domain.UnitAttribute{attr("osmand.batt", "number", `80`), attr("osmand.charge", "boolean", `true`)}

	// Acting as nobody: the key's creator may have been deleted.
	if err := s.ReportPosition(ctx, unit.ID, pos, attrs, nil); err != nil {
		t.Fatal(err)
	}

	ev := <-events
	if ev.Type != domain.EventUpdated || !ev.Unit.HasPosition() || *ev.Unit.Latitude != 52.5 || ev.Unit.UpdatedByID != nil {
		t.Errorf("event = %+v", ev)
	}

	want := []domain.UnitAttribute{
		attr("Kennzeichen", "text", `"B-RK 1"`),
		attr("osmand.batt", "number", `80`),
		attr("osmand.charge", "boolean", `true`),
	}
	if got := ev.Unit.Attributes; !sameAttributes(got, want) {
		t.Errorf("attributes = %v, want %v", got, want)
	}

	// valid=false: no position, the attributes still change.
	if err := s.ReportPosition(ctx, unit.ID, nil, attrs[:1], user); err != nil {
		t.Fatal(err)
	}

	if ev := <-events; len(ev.Unit.Attributes) != 2 || !ev.Unit.HasPosition() {
		t.Errorf("after valid=false: attributes %v, position %t", ev.Unit.Attributes, ev.Unit.HasPosition())
	}

	history, err := s.History(ctx, unit.ID, 10, time.Time{}, time.Time{})
	if err != nil || len(history) != 1 {
		t.Fatalf("history = %v, err = %v; want 1 entry", history, err)
	}
}

func TestReportPositionOutdated(t *testing.T) {
	t.Parallel()

	s, user, _ := newDBService(t)
	ctx := t.Context()

	ts := time.Now().UTC().Truncate(time.Second)
	in := domain.UnitInput{Name: rand.Text()[:8] + "-late", Position: &domain.Position{Latitude: 51, Longitude: 10, Timestamp: ts}}

	unit, err := s.Create(ctx, in, user)
	if err != nil {
		t.Fatal(err)
	}

	events, unsubscribe := s.Subscribe()
	defer unsubscribe()

	old := &domain.Position{Latitude: 50, Longitude: 9, Timestamp: ts.Add(-time.Minute)}
	attrs := []domain.UnitAttribute{attr("osmand.batt", "number", `10`)}

	// Twice: an app resends a report whose answer it missed.
	for range 2 {
		if err := s.ReportPosition(ctx, unit.ID, old, attrs, user); err != nil {
			t.Fatal(err)
		}
	}

	select {
	case ev := <-events:
		t.Errorf("an outdated report sent %+v", ev)
	default:
	}

	got, err := s.Get(ctx, unit.ID)
	if err != nil {
		t.Fatal(err)
	}

	if *got.Latitude != 51 || got.Attributes != nil {
		t.Errorf("unit changed: latitude %v, attributes %v", *got.Latitude, got.Attributes)
	}

	history, err := s.History(ctx, unit.ID, 10, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	if len(history) != 2 || history[1].Latitude != 50 || !history[1].Timestamp.Equal(old.Timestamp) ||
		history[1].RecordedByID == nil || *history[1].RecordedByID != user.ID {
		t.Errorf("history = %+v, want the current and the outdated position", history)
	}

	invalid := &domain.Position{Latitude: 99, Longitude: 9, Timestamp: ts.Add(-2 * time.Minute)}
	if err := s.ReportPosition(ctx, unit.ID, invalid, nil, user); !errors.Is(err, domain.ErrInvalidPosition) {
		t.Errorf("invalid outdated position: err = %v", err)
	}
}

func TestReportPositionSynced(t *testing.T) {
	t.Parallel()

	s, _, db := newDBService(t)
	ctx := t.Context()

	remote := domain.SyncRemote{ID: uuid.New(), Name: remoteName, BaseURL: remoteURL, PollIntervalSec: 60, Enabled: true}
	postgrestest.CreateSyncRemote(t, db, &remote)

	id := uuid.New()
	ts := time.Now().UTC().Truncate(time.Second)

	in := domain.UnitInput{Name: rand.Text()[:8] + "-mirror", Position: &domain.Position{Latitude: 51, Longitude: 10, Timestamp: ts}}
	if _, err := s.UpsertSynced(ctx, remote.ID, id, in); err != nil {
		t.Fatal(err)
	}

	for _, p := range []domain.Position{
		{Latitude: 52, Longitude: 11, Timestamp: ts.Add(time.Second)},
		{Latitude: 52, Longitude: 11, Timestamp: ts.Add(-time.Second)},
	} {
		if err := s.ReportPosition(ctx, id, &p, nil, nil); !errors.Is(err, domain.ErrUnitSynced) {
			t.Errorf("at %s: err = %v, want ErrUnitSynced", p.Timestamp, err)
		}
	}
}
