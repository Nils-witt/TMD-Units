package units_test

import (
	"crypto/rand"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
	"nilswitt.dev/tmd-units/internal/usecase/units"
)

// newDBService needs a scratch PostgreSQL database in TEST_DATABASE_URL,
// e.g. postgres://app:app@localhost:5432/app_test?sslmode=disable.
func newDBService(t *testing.T) (*units.Service, *domain.User, *pgxpool.Pool) {
	t.Helper()

	db := postgrestest.Open(t)

	return units.NewService(postgres.NewUnitStore(db)), postgrestest.CreateUser(t, db, rand.Text()[:8]+"-units"), db
}

func TestPatchWithoutChangesWritesNothing(t *testing.T) {
	t.Parallel()

	s, user, _ := newDBService(t)
	ctx := t.Context()

	ts := time.Now().UTC().Truncate(time.Second)
	in := domain.UnitInput{Name: rand.Text()[:8] + "-noop", Position: &domain.Position{Latitude: 51, Longitude: 10, Timestamp: ts}}

	created, err := s.Create(ctx, in, user)
	if err != nil {
		t.Fatal(err)
	}
	// As stored: PostgreSQL keeps microseconds, the clock may have more.
	unit, err := s.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}

	events, unsubscribe := s.Subscribe()
	defer unsubscribe()

	updated, changed, err := s.Update(ctx, unit.ID, in, user)
	if err != nil {
		t.Fatal(err)
	}

	if len(changed) != 0 {
		t.Errorf("changed = %v, want none", changed)
	}

	if !updated.UpdatedAt.Equal(unit.UpdatedAt) {
		t.Errorf("updatedAt = %s, want unchanged %s", updated.UpdatedAt, unit.UpdatedAt)
	}

	select {
	case ev := <-events:
		t.Errorf("got event %+v, want none", ev)
	default:
	}

	history, err := s.History(ctx, unit.ID, 0, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	if len(history) != 1 {
		t.Errorf("history has %d entries, want 1", len(history))
	}

	in.Name += "-renamed"
	if _, changed, err := s.Update(ctx, unit.ID, in, user); err != nil || len(changed) != 1 {
		t.Fatalf("rename: changed = %v, err = %v; want [name]", changed, err)
	}

	select {
	case ev := <-events:
		if ev.Type != domain.EventUpdated {
			t.Errorf("event type = %s, want %s", ev.Type, domain.EventUpdated)
		}
	default:
		t.Error("rename published no event")
	}
}

func TestSetPosition(t *testing.T) {
	t.Parallel()

	s, user, _ := newDBService(t)
	ctx := t.Context()

	ts := time.Now().UTC().Truncate(time.Second)

	unit, err := s.Create(ctx, domain.UnitInput{Name: rand.Text()[:8] + "-position"}, user)
	if err != nil {
		t.Fatal(err)
	}

	p := &domain.Position{Latitude: 51, Longitude: 10, Timestamp: ts}

	updated, err := s.SetPosition(ctx, unit.ID, p, user)
	if err != nil || !updated.HasPosition() || *updated.Latitude != 51 {
		t.Fatalf("set: unit = %+v, err = %v; want position 51/10", updated, err)
	}

	// Update leaves the position alone, even when its input has none.
	updated, _, err = s.Update(ctx, unit.ID, domain.UnitInput{Name: unit.Name + "-renamed"}, user)
	if err != nil || !updated.HasPosition() {
		t.Fatalf("update: unit = %+v, err = %v; want the position kept", updated, err)
	}

	if _, err := s.SetPosition(ctx, unit.ID, &domain.Position{Latitude: 91, Longitude: 0, Timestamp: ts}, user); !errors.Is(err, domain.ErrInvalidPosition) {
		t.Errorf("invalid: err = %v, want domain.ErrInvalidPosition", err)
	}

	updated, err = s.SetPosition(ctx, unit.ID, nil, user)
	if err != nil || updated.HasPosition() {
		t.Fatalf("clear: unit = %+v, err = %v; want no position", updated, err)
	}

	history, err := s.History(ctx, unit.ID, 0, time.Time{}, time.Time{})
	if err != nil || len(history) != 1 {
		t.Fatalf("history = %+v, %v; want the one position set", history, err)
	}
}

func TestSetStatus(t *testing.T) {
	t.Parallel()

	s, user, _ := newDBService(t)
	ctx := t.Context()

	events, stop := s.Subscribe()
	defer stop()

	ts := time.Now().UTC().Truncate(time.Second)

	unit, err := s.Create(ctx, domain.UnitInput{Name: rand.Text()[:8] + "-status"}, user)
	if err != nil {
		t.Fatal(err)
	}

	<-events // created

	updated, err := s.SetStatus(ctx, unit.ID, &domain.Status{Code: 3, Timestamp: ts}, user)
	if err != nil || updated.Status == nil || *updated.Status != 3 || !updated.StatusTimestamp.Equal(ts) {
		t.Fatalf("set: unit = %+v, err = %v; want status 3", updated, err)
	}

	if ev := <-events; ev.Type != domain.EventUpdated || ev.Unit == nil || *ev.Unit.Status != 3 {
		t.Fatalf("event = %+v, want an update with status 3", ev)
	}

	// Reporting the same status again, later, changes nothing.
	again, err := s.SetStatus(ctx, unit.ID, &domain.Status{Code: 3, Timestamp: ts.Add(time.Minute)}, user)
	if err != nil || !again.StatusTimestamp.Equal(ts) {
		t.Fatalf("repeat: unit = %+v, err = %v; want the first timestamp kept", again, err)
	}

	select {
	case ev := <-events:
		t.Fatalf("repeat sent event %+v", ev)
	default:
	}

	// Update leaves the status alone.
	updated, _, err = s.Update(ctx, unit.ID, domain.UnitInput{Name: unit.Name + "-renamed"}, user)
	if err != nil || updated.Status == nil {
		t.Fatalf("update: unit = %+v, err = %v; want the status kept", updated, err)
	}

	<-events

	for _, code := range []int{-1, 10} {
		if _, err := s.SetStatus(ctx, unit.ID, &domain.Status{Code: code, Timestamp: ts}, user); !errors.Is(err, domain.ErrInvalidStatus) {
			t.Errorf("code %d: err = %v, want domain.ErrInvalidStatus", code, err)
		}
	}

	updated, err = s.SetStatus(ctx, unit.ID, nil, user)
	if err != nil || updated.Status != nil || updated.StatusTimestamp != nil {
		t.Fatalf("clear: unit = %+v, err = %v; want no status", updated, err)
	}
}

//nolint:paralleltest // DeleteHistoryBefore prunes every unit's history, so it runs before the parallel tests.
func TestDeleteHistoryBeforeKeepsNewest(t *testing.T) {
	s, user, db := newDBService(t)
	ctx := t.Context()

	old := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
	in := domain.UnitInput{Name: rand.Text()[:8] + "-history", Position: &domain.Position{Latitude: 1, Longitude: 1, Timestamp: old}}

	unit, err := s.Create(ctx, in, user)
	if err != nil {
		t.Fatal(err)
	}

	for i := 1; i <= 2; i++ {
		p := &domain.Position{Latitude: 1, Longitude: float64(1 + i), Timestamp: old.Add(time.Duration(i) * time.Hour)}
		if _, err := s.SetPosition(ctx, unit.ID, p, user); err != nil {
			t.Fatal(err)
		}
	}

	// All three entries are older than the cutoff; only the newest survives.
	if _, err := postgres.NewUnitStore(db).DeleteHistoryBefore(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}

	history, err := s.History(ctx, unit.ID, 0, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	if len(history) != 1 || history[0].Longitude != 3 {
		t.Fatalf("history = %+v, want only the newest entry (lon 3)", history)
	}
}

func TestGroups(t *testing.T) {
	t.Parallel()

	s, user, db := newDBService(t)
	ctx := t.Context()

	prefix := rand.Text()[:8]
	a := postgrestest.CreateGroup(t, db, prefix+"-a")
	b := postgrestest.CreateGroup(t, db, prefix+"-b")

	names := func(u *domain.Unit) []string {
		var out []string
		for _, g := range u.Groups {
			out = append(out, g.Name)
		}

		return out
	}

	unit, err := s.Create(ctx, domain.UnitInput{Name: rand.Text()[:8] + "-groups", GroupIDs: []uint{b.ID, a.ID, a.ID}}, user)
	if err != nil {
		t.Fatal(err)
	}

	if got := names(unit); !slices.Equal(got, []string{a.Name, b.Name}) {
		t.Fatalf("create: groups = %v, want [%s %s]", got, a.Name, b.Name)
	}

	// Update keeps the groups when its input has none.
	updated, changed, err := s.Update(ctx, unit.ID, domain.UnitInput{Name: unit.Name}, user)
	if err != nil || len(changed) != 0 || len(updated.Groups) != 2 {
		t.Fatalf("update without groups: groups = %v, changed = %v, err = %v; want both kept", names(updated), changed, err)
	}

	updated, changed, err = s.Update(ctx, unit.ID, domain.UnitInput{Name: unit.Name, GroupIDs: []uint{b.ID}}, user)
	if err != nil || !slices.Equal(changed, []domain.Field{domain.FieldGroups}) || !slices.Equal(names(updated), []string{b.Name}) {
		t.Fatalf("update: groups = %v, changed = %v, err = %v; want [%s], [groups]", names(updated), changed, err, b.Name)
	}

	if _, _, err := s.Update(ctx, unit.ID, domain.UnitInput{Name: unit.Name, GroupIDs: []uint{0}}, user); !errors.Is(err, domain.ErrGroupNotFound) {
		t.Errorf("unknown group: err = %v, want domain.ErrGroupNotFound", err)
	}

	// Setting the position leaves the groups alone.
	updated, err = s.SetPosition(ctx, unit.ID, &domain.Position{Latitude: 1, Longitude: 1, Timestamp: time.Now()}, user)
	if err != nil || !slices.Equal(names(updated), []string{b.Name}) {
		t.Fatalf("set position: groups = %v, err = %v; want [%s]", names(updated), err, b.Name)
	}

	updated, changed, err = s.Patch(ctx, unit.ID, func(in *domain.UnitInput) { in.GroupIDs = nil }, user)
	if err != nil || !slices.Equal(changed, []domain.Field{domain.FieldGroups}) || len(updated.Groups) != 0 {
		t.Fatalf("clear: groups = %v, changed = %v, err = %v; want none", names(updated), changed, err)
	}

	// Deleting a group removes it from its units.
	if _, _, err := s.Update(ctx, unit.ID, domain.UnitInput{Name: unit.Name, GroupIDs: []uint{a.ID}}, user); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Exec(ctx, `DELETE FROM groups WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}

	if got, err := s.Get(ctx, unit.ID); err != nil || len(got.Groups) != 0 {
		t.Fatalf("after group delete: groups = %v, err = %v; want none", names(got), err)
	}
}

func TestStatusRequests(t *testing.T) {
	t.Parallel()

	s, user, _ := newDBService(t)
	ctx := t.Context()

	events, stop := s.Subscribe()
	defer stop()

	ts := time.Now().UTC().Truncate(time.Second)

	unit, err := s.Create(ctx, domain.UnitInput{Name: rand.Text()[:8] + "-requests"}, user)
	if err != nil {
		t.Fatal(err)
	}

	<-events // created

	if _, err := s.SetStatus(ctx, unit.ID, &domain.Status{Code: 3, Timestamp: ts}, user); err != nil {
		t.Fatal(err)
	}

	<-events

	// A 5 keeps the status and is recorded as a pending request.
	updated, err := s.SetStatus(ctx, unit.ID, &domain.Status{Code: 5, Timestamp: ts.Add(time.Minute)}, user)
	if err != nil {
		t.Fatal(err)
	}

	if *updated.Status != 3 || !updated.StatusTimestamp.Equal(ts) {
		t.Errorf("status = %d at %s, want 3 kept", *updated.Status, updated.StatusTimestamp)
	}

	if len(updated.StatusRequests) != 1 || updated.StatusRequests[0].Code != 5 || updated.StatusRequests[0].AcknowledgedAt != nil {
		t.Fatalf("requests = %+v, want one pending 5", updated.StatusRequests)
	}

	if ev := <-events; ev.Type != domain.EventUpdated || len(ev.Unit.StatusRequests) != 1 {
		t.Fatalf("event = %+v, want an update with the request", ev)
	}

	// The same report again changes nothing; a 0 is a request of its own.
	if _, err := s.SetStatus(ctx, unit.ID, &domain.Status{Code: 5, Timestamp: ts.Add(time.Minute)}, user); err != nil {
		t.Fatal(err)
	}

	select {
	case ev := <-events:
		t.Fatalf("repeat sent event %+v", ev)
	default:
	}

	updated, err = s.SetStatus(ctx, unit.ID, &domain.Status{Code: 0, Timestamp: ts.Add(2 * time.Minute)}, user)
	if err != nil || len(updated.StatusRequests) != 2 || updated.StatusRequests[0].Code != 0 {
		t.Fatalf("0: requests = %+v, err = %v; want 0 and 5", updated.StatusRequests, err)
	}

	<-events

	acked, err := s.AcknowledgeRequest(ctx, unit.ID, 5, user)
	if err != nil {
		t.Fatal(err)
	}

	r := acked.StatusRequests[1]
	if r.Code != 5 || r.AcknowledgedAt == nil || r.AcknowledgedBy == nil || *r.AcknowledgedBy != user.Username {
		t.Fatalf("acknowledged = %+v", r)
	}

	if acked.StatusRequests[0].AcknowledgedAt != nil {
		t.Errorf("0 was acknowledged too")
	}

	<-events

	if _, err := s.AcknowledgeRequest(ctx, unit.ID, 5, user); err != nil {
		t.Errorf("acknowledge again: %v", err)
	}

	if _, err := s.AcknowledgeRequest(ctx, unit.ID, 9, user); !errors.Is(err, domain.ErrRequestNotFound) {
		t.Errorf("acknowledge 9: err = %v, want domain.ErrRequestNotFound", err)
	}

	// A new 5 replaces the acknowledged one and is pending again.
	later := ts.Add(3 * time.Minute)

	updated, err = s.SetStatus(ctx, unit.ID, &domain.Status{Code: 5, Timestamp: later}, user)
	if err != nil {
		t.Fatal(err)
	}

	r = updated.StatusRequests[1]
	if len(updated.StatusRequests) != 2 || !r.Timestamp.Equal(later) || r.AcknowledgedAt != nil || r.AcknowledgedBy != nil {
		t.Fatalf("replaced = %+v, want a pending 5 at %s", updated.StatusRequests, later)
	}

	if *updated.Status != 3 {
		t.Errorf("status = %d, want 3", *updated.Status)
	}

	// Update keeps the requests.
	updated, _, err = s.Update(ctx, unit.ID, domain.UnitInput{Name: unit.Name + "-renamed"}, user)
	if err != nil || len(updated.StatusRequests) != 2 {
		t.Fatalf("update: requests = %+v, err = %v; want them kept", updated.StatusRequests, err)
	}
}

func TestImport(t *testing.T) {
	t.Parallel()

	s, user, db := newDBService(t)
	ctx := t.Context()

	prefix := rand.Text()[:8]

	group := postgrestest.CreateGroup(t, db, prefix+"-g")

	existing, err := s.Create(ctx, domain.UnitInput{Name: prefix + "-a", Symbol: &domain.UnitSymbol{Grundzeichen: symbolVehicle}}, user)
	if err != nil {
		t.Fatal(err)
	}

	unchanged, err := s.Create(ctx, domain.UnitInput{Name: prefix + "-c"}, user)
	if err != nil {
		t.Fatal(err)
	}

	csv := "id,name,tactical_number,groups\n" +
		existing.ID.String() + "," + prefix + "-renamed,1," + group.Name + "\n" +
		"," + prefix + "-b,2,\n" +
		"," + prefix + "-c,,\n"

	rows, err := domain.ParseCSV(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}

	imported, err := s.Import(ctx, rows, user)
	if err != nil {
		t.Fatal(err)
	}

	if len(imported) != 3 {
		t.Fatalf("imported %d units, want 3", len(imported))
	}

	a, b, c := imported[0], imported[1], imported[2]
	if a.Created || a.Unit.ID != existing.ID || a.Unit.Name != prefix+"-renamed" {
		t.Errorf("by id: %+v, want existing unit renamed", a.Unit)
	}

	if a.Unit.Symbol == nil || a.Unit.Symbol.Grundzeichen != symbolVehicle {
		t.Errorf("by id: symbol = %v, want kept as the file has no symbol columns", a.Unit.Symbol)
	}

	if len(a.Unit.Groups) != 1 || a.Unit.Groups[0].ID != group.ID {
		t.Errorf("by id: groups = %v, want [%s]", a.Unit.Groups, group.Name)
	}

	if !b.Created || b.Unit.TacticalName == nil || b.Unit.TacticalName.Number != "2" {
		t.Errorf("new: %+v, want created with number 2", b)
	}

	if c.Created || c.Unit.ID != unchanged.ID || len(c.Changed) != 0 {
		t.Errorf("by name: %+v, want matched and unchanged", c)
	}

	// A failing row rolls back the whole import and names its line.
	rows, err = domain.ParseCSV(strings.NewReader("name,groups\n" + prefix + "-d,\n" + prefix + "-e," + prefix + "-missing\n"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Import(ctx, rows, user); !errors.Is(err, domain.ErrGroupNotFound) || !strings.Contains(err.Error(), "line 3") {
		t.Errorf("unknown group: err = %v, want domain.ErrGroupNotFound on line 3", err)
	}

	rows, err = domain.ParseCSV(strings.NewReader("name\n" + prefix + "-d\n" + prefix + "-d\n"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Import(ctx, rows, user); !errors.Is(err, domain.ErrInvalidCSV) {
		t.Errorf("duplicate row: err = %v, want domain.ErrInvalidCSV", err)
	}

	var count int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM units WHERE name = $1`, prefix+"-d").Scan(&count); err != nil || count != 0 {
		t.Errorf("after failed imports: %d units named %s-d, err = %v; want none", count, prefix, err)
	}
}

func TestPositionsAt(t *testing.T) {
	t.Parallel()

	s, user, _ := newDBService(t)
	ctx := t.Context()

	t0 := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)

	early, err := s.Create(ctx, domain.UnitInput{Name: rand.Text()[:8] + "-at-early"}, user)
	if err != nil {
		t.Fatal(err)
	}

	late, err := s.Create(ctx, domain.UnitInput{Name: rand.Text()[:8] + "-at-late"}, user)
	if err != nil {
		t.Fatal(err)
	}

	for _, set := range []struct {
		id  uuid.UUID
		lat float64
		at  time.Time
	}{
		{early.ID, 50, t0},
		{early.ID, 51, t0.Add(10 * time.Minute)},
		{late.ID, 52, t0.Add(20 * time.Minute)},
	} {
		if _, err := s.SetPosition(ctx, set.id, &domain.Position{Latitude: set.lat, Longitude: 10, Timestamp: set.at}, user); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name string
		at   time.Time
		// want is the latitude per unit; a unit missing was nowhere yet.
		want map[uuid.UUID]float64
	}{
		{"before any", t0.Add(-time.Minute), map[uuid.UUID]float64{}},
		{"at the first", t0, map[uuid.UUID]float64{early.ID: 50}},
		{"between", t0.Add(15 * time.Minute), map[uuid.UUID]float64{early.ID: 51}},
		{"after all", t0.Add(time.Hour), map[uuid.UUID]float64{early.ID: 51, late.ID: 52}},
	}
	for _, tt := range tests {
		positions, err := s.PositionsAt(ctx, tt.at)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		// Other tests' units share the database.
		got := map[uuid.UUID]float64{}

		for _, p := range positions {
			if p.UnitID == early.ID || p.UnitID == late.ID {
				got[p.UnitID] = p.Latitude
			}
		}

		if !maps.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}
