package units

import (
	"crypto/rand"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-units/internal/database"
	"nilswitt.dev/tmd-units/internal/models"
)

// newDBService needs a scratch PostgreSQL database in TEST_DATABASE_URL,
// e.g. postgres://app:app@localhost:5432/app_test?sslmode=disable.
func newDBService(t *testing.T) (*Service, *models.User) {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	db, err := database.Connect(dsn)
	if err != nil {
		t.Fatal(err)
	}

	user := &models.User{Username: rand.Text()[:8] + "-units"}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}

	return NewService(db), user
}

func TestPatchWithoutChangesWritesNothing(t *testing.T) {
	t.Parallel()

	s, user := newDBService(t)
	ctx := t.Context()

	ts := time.Now().UTC().Truncate(time.Second)
	in := Input{Name: rand.Text()[:8] + "-noop", Position: &Position{Latitude: 51, Longitude: 10, Timestamp: ts}}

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
		if ev.Type != EventUpdated {
			t.Errorf("event type = %s, want %s", ev.Type, EventUpdated)
		}
	default:
		t.Error("rename published no event")
	}
}

func TestSetPosition(t *testing.T) {
	t.Parallel()

	s, user := newDBService(t)
	ctx := t.Context()

	ts := time.Now().UTC().Truncate(time.Second)

	unit, err := s.Create(ctx, Input{Name: rand.Text()[:8] + "-position"}, user)
	if err != nil {
		t.Fatal(err)
	}

	p := &Position{Latitude: 51, Longitude: 10, Timestamp: ts}

	updated, err := s.SetPosition(ctx, unit.ID, p, user)
	if err != nil || !updated.HasPosition() || *updated.Latitude != 51 {
		t.Fatalf("set: unit = %+v, err = %v; want position 51/10", updated, err)
	}

	// Update leaves the position alone, even when its input has none.
	updated, _, err = s.Update(ctx, unit.ID, Input{Name: unit.Name + "-renamed"}, user)
	if err != nil || !updated.HasPosition() {
		t.Fatalf("update: unit = %+v, err = %v; want the position kept", updated, err)
	}

	if _, err := s.SetPosition(ctx, unit.ID, &Position{Latitude: 91, Longitude: 0, Timestamp: ts}, user); !errors.Is(err, ErrInvalidPosition) {
		t.Errorf("invalid: err = %v, want ErrInvalidPosition", err)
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

	s, user := newDBService(t)
	ctx := t.Context()

	events, stop := s.Subscribe()
	defer stop()

	ts := time.Now().UTC().Truncate(time.Second)

	unit, err := s.Create(ctx, Input{Name: rand.Text()[:8] + "-status"}, user)
	if err != nil {
		t.Fatal(err)
	}

	<-events // created

	updated, err := s.SetStatus(ctx, unit.ID, &Status{Code: 3, Timestamp: ts}, user)
	if err != nil || updated.Status == nil || *updated.Status != 3 || !updated.StatusTimestamp.Equal(ts) {
		t.Fatalf("set: unit = %+v, err = %v; want status 3", updated, err)
	}

	if ev := <-events; ev.Type != EventUpdated || ev.Unit == nil || *ev.Unit.Status != 3 {
		t.Fatalf("event = %+v, want an update with status 3", ev)
	}

	// Reporting the same status again, later, changes nothing.
	again, err := s.SetStatus(ctx, unit.ID, &Status{Code: 3, Timestamp: ts.Add(time.Minute)}, user)
	if err != nil || !again.StatusTimestamp.Equal(ts) {
		t.Fatalf("repeat: unit = %+v, err = %v; want the first timestamp kept", again, err)
	}

	select {
	case ev := <-events:
		t.Fatalf("repeat sent event %+v", ev)
	default:
	}

	// Update leaves the status alone.
	updated, _, err = s.Update(ctx, unit.ID, Input{Name: unit.Name + "-renamed"}, user)
	if err != nil || updated.Status == nil {
		t.Fatalf("update: unit = %+v, err = %v; want the status kept", updated, err)
	}

	<-events

	for _, code := range []int{-1, 10} {
		if _, err := s.SetStatus(ctx, unit.ID, &Status{Code: code, Timestamp: ts}, user); !errors.Is(err, ErrInvalidStatus) {
			t.Errorf("code %d: err = %v, want ErrInvalidStatus", code, err)
		}
	}

	updated, err = s.SetStatus(ctx, unit.ID, nil, user)
	if err != nil || updated.Status != nil || updated.StatusTimestamp != nil {
		t.Fatalf("clear: unit = %+v, err = %v; want no status", updated, err)
	}
}

//nolint:paralleltest // deleteHistoryBefore prunes every unit's history, so it runs before the parallel tests.
func TestDeleteHistoryBeforeKeepsNewest(t *testing.T) {
	s, user := newDBService(t)
	ctx := t.Context()

	old := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
	in := Input{Name: rand.Text()[:8] + "-history", Position: &Position{Latitude: 1, Longitude: 1, Timestamp: old}}

	unit, err := s.Create(ctx, in, user)
	if err != nil {
		t.Fatal(err)
	}

	for i := 1; i <= 2; i++ {
		p := &Position{Latitude: 1, Longitude: float64(1 + i), Timestamp: old.Add(time.Duration(i) * time.Hour)}
		if _, err := s.SetPosition(ctx, unit.ID, p, user); err != nil {
			t.Fatal(err)
		}
	}

	// All three entries are older than the cutoff; only the newest survives.
	if _, err := s.deleteHistoryBefore(ctx, time.Now()); err != nil {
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

	s, user := newDBService(t)
	ctx := t.Context()

	prefix := rand.Text()[:8]
	a := models.Group{Name: prefix + "-a"}

	b := models.Group{Name: prefix + "-b"}
	for _, g := range []*models.Group{&a, &b} {
		if err := s.db.Create(g).Error; err != nil {
			t.Fatal(err)
		}
	}

	names := func(u *models.Unit) []string {
		var out []string
		for _, g := range u.Groups {
			out = append(out, g.Name)
		}

		return out
	}

	unit, err := s.Create(ctx, Input{Name: rand.Text()[:8] + "-groups", GroupIDs: []uint{b.ID, a.ID, a.ID}}, user)
	if err != nil {
		t.Fatal(err)
	}

	if got := names(unit); !slices.Equal(got, []string{a.Name, b.Name}) {
		t.Fatalf("create: groups = %v, want [%s %s]", got, a.Name, b.Name)
	}

	// Update keeps the groups when its input has none.
	updated, changed, err := s.Update(ctx, unit.ID, Input{Name: unit.Name}, user)
	if err != nil || len(changed) != 0 || len(updated.Groups) != 2 {
		t.Fatalf("update without groups: groups = %v, changed = %v, err = %v; want both kept", names(updated), changed, err)
	}

	updated, changed, err = s.Update(ctx, unit.ID, Input{Name: unit.Name, GroupIDs: []uint{b.ID}}, user)
	if err != nil || !slices.Equal(changed, []Field{FieldGroups}) || !slices.Equal(names(updated), []string{b.Name}) {
		t.Fatalf("update: groups = %v, changed = %v, err = %v; want [%s], [groups]", names(updated), changed, err, b.Name)
	}

	if _, _, err := s.Update(ctx, unit.ID, Input{Name: unit.Name, GroupIDs: []uint{0}}, user); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("unknown group: err = %v, want ErrGroupNotFound", err)
	}

	// Setting the position leaves the groups alone.
	updated, err = s.SetPosition(ctx, unit.ID, &Position{Latitude: 1, Longitude: 1, Timestamp: time.Now()}, user)
	if err != nil || !slices.Equal(names(updated), []string{b.Name}) {
		t.Fatalf("set position: groups = %v, err = %v; want [%s]", names(updated), err, b.Name)
	}

	updated, changed, err = s.Patch(ctx, unit.ID, func(in *Input) { in.GroupIDs = nil }, user)
	if err != nil || !slices.Equal(changed, []Field{FieldGroups}) || len(updated.Groups) != 0 {
		t.Fatalf("clear: groups = %v, changed = %v, err = %v; want none", names(updated), changed, err)
	}

	// Deleting a group removes it from its units.
	if _, _, err := s.Update(ctx, unit.ID, Input{Name: unit.Name, GroupIDs: []uint{a.ID}}, user); err != nil {
		t.Fatal(err)
	}

	if err := s.db.Delete(&a).Error; err != nil {
		t.Fatal(err)
	}

	if got, err := s.Get(ctx, unit.ID); err != nil || len(got.Groups) != 0 {
		t.Fatalf("after group delete: groups = %v, err = %v; want none", names(got), err)
	}
}

func TestStatusRequests(t *testing.T) {
	t.Parallel()

	s, user := newDBService(t)
	ctx := t.Context()

	events, stop := s.Subscribe()
	defer stop()

	ts := time.Now().UTC().Truncate(time.Second)

	unit, err := s.Create(ctx, Input{Name: rand.Text()[:8] + "-requests"}, user)
	if err != nil {
		t.Fatal(err)
	}

	<-events // created

	if _, err := s.SetStatus(ctx, unit.ID, &Status{Code: 3, Timestamp: ts}, user); err != nil {
		t.Fatal(err)
	}

	<-events

	// A 5 keeps the status and is recorded as a pending request.
	updated, err := s.SetStatus(ctx, unit.ID, &Status{Code: 5, Timestamp: ts.Add(time.Minute)}, user)
	if err != nil {
		t.Fatal(err)
	}

	if *updated.Status != 3 || !updated.StatusTimestamp.Equal(ts) {
		t.Errorf("status = %d at %s, want 3 kept", *updated.Status, updated.StatusTimestamp)
	}

	if len(updated.StatusRequests) != 1 || updated.StatusRequests[0].Code != 5 || updated.StatusRequests[0].AcknowledgedAt != nil {
		t.Fatalf("requests = %+v, want one pending 5", updated.StatusRequests)
	}

	if ev := <-events; ev.Type != EventUpdated || len(ev.Unit.StatusRequests) != 1 {
		t.Fatalf("event = %+v, want an update with the request", ev)
	}

	// The same report again changes nothing; a 0 is a request of its own.
	if _, err := s.SetStatus(ctx, unit.ID, &Status{Code: 5, Timestamp: ts.Add(time.Minute)}, user); err != nil {
		t.Fatal(err)
	}

	select {
	case ev := <-events:
		t.Fatalf("repeat sent event %+v", ev)
	default:
	}

	updated, err = s.SetStatus(ctx, unit.ID, &Status{Code: 0, Timestamp: ts.Add(2 * time.Minute)}, user)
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

	if _, err := s.AcknowledgeRequest(ctx, unit.ID, 9, user); !errors.Is(err, ErrRequestNotFound) {
		t.Errorf("acknowledge 9: err = %v, want ErrRequestNotFound", err)
	}

	// A new 5 replaces the acknowledged one and is pending again.
	later := ts.Add(3 * time.Minute)

	updated, err = s.SetStatus(ctx, unit.ID, &Status{Code: 5, Timestamp: later}, user)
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
	updated, _, err = s.Update(ctx, unit.ID, Input{Name: unit.Name + "-renamed"}, user)
	if err != nil || len(updated.StatusRequests) != 2 {
		t.Fatalf("update: requests = %+v, err = %v; want them kept", updated.StatusRequests, err)
	}
}

//nolint:paralleltest // runs the startup migration, which other tests' connections must not run at the same time.
func TestConnectMovesRequestStatuses(t *testing.T) {
	s, user := newDBService(t)
	ctx := t.Context()

	ts := time.Now().UTC().Truncate(time.Second)

	unit, err := s.Create(ctx, Input{Name: rand.Text()[:8] + "-legacy"}, user)
	if err != nil {
		t.Fatal(err)
	}
	// As stored before requests existed.
	if err := s.db.Model(&models.Unit{}).Where("id = ?", unit.ID).Updates(map[string]any{"status": 5, "status_timestamp": ts}).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := database.Connect(os.Getenv("TEST_DATABASE_URL")); err != nil {
		t.Fatal(err)
	}

	got, err := s.Get(ctx, unit.ID)
	if err != nil {
		t.Fatal(err)
	}

	if got.Status != nil || got.StatusTimestamp != nil {
		t.Errorf("status = %v, want none", *got.Status)
	}

	if len(got.StatusRequests) != 1 || got.StatusRequests[0].Code != 5 || !got.StatusRequests[0].Timestamp.Equal(ts) || got.StatusRequests[0].AcknowledgedAt != nil {
		t.Errorf("requests = %+v, want a pending 5 at %s", got.StatusRequests, ts)
	}
}

func TestImport(t *testing.T) {
	t.Parallel()

	s, user := newDBService(t)
	ctx := t.Context()

	prefix := rand.Text()[:8]

	group := models.Group{Name: prefix + "-g"}
	if err := s.db.Create(&group).Error; err != nil {
		t.Fatal(err)
	}

	existing, err := s.Create(ctx, Input{Name: prefix + "-a", Symbol: &models.UnitSymbol{Grundzeichen: symbolVehicle}}, user)
	if err != nil {
		t.Fatal(err)
	}

	unchanged, err := s.Create(ctx, Input{Name: prefix + "-c"}, user)
	if err != nil {
		t.Fatal(err)
	}

	csv := "id,name,tactical_number,groups\n" +
		existing.ID.String() + "," + prefix + "-renamed,1," + group.Name + "\n" +
		"," + prefix + "-b,2,\n" +
		"," + prefix + "-c,,\n"

	rows, err := ParseCSV(strings.NewReader(csv))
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
	rows, err = ParseCSV(strings.NewReader("name,groups\n" + prefix + "-d,\n" + prefix + "-e," + prefix + "-missing\n"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Import(ctx, rows, user); !errors.Is(err, ErrGroupNotFound) || !strings.Contains(err.Error(), "line 3") {
		t.Errorf("unknown group: err = %v, want ErrGroupNotFound on line 3", err)
	}

	rows, err = ParseCSV(strings.NewReader("name\n" + prefix + "-d\n" + prefix + "-d\n"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Import(ctx, rows, user); !errors.Is(err, ErrInvalidCSV) {
		t.Errorf("duplicate row: err = %v, want ErrInvalidCSV", err)
	}

	var count int64
	if err := s.db.Model(&models.Unit{}).Where("name = ?", prefix+"-d").Count(&count).Error; err != nil || count != 0 {
		t.Errorf("after failed imports: %d units named %s-d, err = %v; want none", count, prefix, err)
	}
}
