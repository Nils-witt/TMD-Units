package units_test

import (
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"

	"github.com/google/uuid"
)

func TestUpsertSynced(t *testing.T) {
	t.Parallel()

	s, user, db := newDBService(t)
	ctx := t.Context()

	remote := domain.SyncRemote{ID: uuid.New(), Name: "remote", BaseURL: "https://remote.example", PollIntervalSec: 60, Enabled: true}
	postgrestest.CreateSyncRemote(t, db, &remote)

	events, unsubscribe := s.Subscribe()
	defer unsubscribe()

	id := uuid.New()
	ts := time.Now().UTC().Truncate(time.Second)

	in := domain.UnitInput{Name: rand.Text()[:8] + "-synced", Position: &domain.Position{Latitude: 51, Longitude: 10, Timestamp: ts}}
	if changed, err := s.UpsertSynced(ctx, remote.ID, id, in); err != nil || !changed {
		t.Fatalf("create: changed = %v, err = %v", changed, err)
	}

	if ev := <-events; ev.Type != domain.EventCreated || ev.Unit.SyncRemote == nil || ev.Unit.SyncRemote.Name != "remote" {
		t.Errorf("create event = %+v", ev)
	}

	if changed, err := s.UpsertSynced(ctx, remote.ID, id, in); err != nil || changed {
		t.Fatalf("unchanged: changed = %v, err = %v", changed, err)
	}

	in.Position = &domain.Position{Latitude: 52, Longitude: 10, Timestamp: ts.Add(time.Minute)}
	if changed, err := s.UpsertSynced(ctx, remote.ID, id, in); err != nil || !changed {
		t.Fatalf("move: changed = %v, err = %v", changed, err)
	}

	history, err := s.History(ctx, id, 0, time.Time{}, time.Time{})
	if err != nil || len(history) != 2 || history[0].RecordedByID != nil {
		t.Fatalf("history = %+v, %v; want 2 entries without a user", history, err)
	}

	// Requests are mirrored as the remote has them, acknowledgements included.
	ackAt, ackBy := ts.Add(2*time.Minute), "remote-user"

	in.StatusRequests = []domain.StatusRequest{{Code: 5, Timestamp: ts, AcknowledgedAt: &ackAt, AcknowledgedBy: &ackBy}, {Code: 0, Timestamp: ts}}
	if changed, err := s.UpsertSynced(ctx, remote.ID, id, in); err != nil || !changed {
		t.Fatalf("requests: changed = %v, err = %v", changed, err)
	}

	mirrored, err := s.Get(ctx, id)
	if err != nil || len(mirrored.StatusRequests) != 2 || mirrored.StatusRequests[1].AcknowledgedBy == nil || *mirrored.StatusRequests[1].AcknowledgedBy != ackBy {
		t.Fatalf("mirrored requests = %+v, %v", mirrored.StatusRequests, err)
	}

	if changed, err := s.UpsertSynced(ctx, remote.ID, id, in); err != nil || changed {
		t.Fatalf("requests unchanged: changed = %v, err = %v", changed, err)
	}

	if _, err := s.AcknowledgeRequest(ctx, id, 0, user); !errors.Is(err, domain.ErrUnitSynced) {
		t.Errorf("local acknowledgement: err = %v, want domain.ErrUnitSynced", err)
	}

	in.StatusRequests = nil
	if changed, err := s.UpsertSynced(ctx, remote.ID, id, in); err != nil || !changed {
		t.Fatalf("requests removed: changed = %v, err = %v", changed, err)
	}

	// Only the remote changes it.
	if _, _, err := s.Update(ctx, id, in, user); !errors.Is(err, domain.ErrUnitSynced) {
		t.Errorf("local update: err = %v, want domain.ErrUnitSynced", err)
	}

	if _, err := s.SetPosition(ctx, id, nil, user); !errors.Is(err, domain.ErrUnitSynced) {
		t.Errorf("local position change: err = %v, want domain.ErrUnitSynced", err)
	}

	if _, err := s.Delete(ctx, id); !errors.Is(err, domain.ErrUnitSynced) {
		t.Errorf("local delete: err = %v, want domain.ErrUnitSynced", err)
	}

	// Another remote, or a local unit, is never taken over.
	local, err := s.Create(ctx, domain.UnitInput{Name: rand.Text()[:8] + "-local"}, user)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.UpsertSynced(ctx, remote.ID, local.ID, domain.UnitInput{Name: local.Name + "-x"}); !errors.Is(err, domain.ErrNotMirrored) {
		t.Errorf("local unit: err = %v, want domain.ErrNotMirrored", err)
	}

	if _, err := s.UpsertSynced(ctx, uuid.New(), id, in); !errors.Is(err, domain.ErrNotMirrored) {
		t.Errorf("other remote: err = %v, want domain.ErrNotMirrored", err)
	}

	ids, err := s.SyncedIDs(ctx, remote.ID)
	if err != nil || len(ids) != 1 || ids[0] != id {
		t.Fatalf("synced IDs = %v, %v", ids, err)
	}

	if deleted, err := s.DeleteSynced(ctx, remote.ID, local.ID); err != nil || deleted {
		t.Errorf("delete local via sync: deleted = %v, err = %v", deleted, err)
	}

	if deleted, err := s.DeleteSynced(ctx, remote.ID, id); err != nil || !deleted {
		t.Errorf("delete synced: deleted = %v, err = %v", deleted, err)
	}

	if _, err := s.Delete(ctx, local.ID); err != nil {
		t.Errorf("local delete of local unit: %v", err)
	}
}

func TestDeletingRemoteKeepsUnitsAsLocal(t *testing.T) {
	t.Parallel()

	s, _, db := newDBService(t)
	ctx := t.Context()

	remote := domain.SyncRemote{ID: uuid.New(), Name: "gone", BaseURL: "https://remote.example", PollIntervalSec: 60}
	postgrestest.CreateSyncRemote(t, db, &remote)

	id := uuid.New()
	if _, err := s.UpsertSynced(ctx, remote.ID, id, domain.UnitInput{Name: rand.Text()[:8] + "-orphan"}); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Exec(ctx, `DELETE FROM sync_remotes WHERE id = $1`, remote.ID); err != nil {
		t.Fatal(err)
	}

	unit, err := s.Get(ctx, id)
	if err != nil || unit.SyncRemoteID != nil {
		t.Fatalf("unit = %+v, %v; want a local unit", unit, err)
	}

	if _, err := s.Delete(ctx, id); err != nil {
		t.Errorf("delete: %v", err)
	}
}
