package tracking_test

import (
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
	"nilswitt.dev/tmd-units/internal/usecase/tracking"
	"nilswitt.dev/tmd-units/internal/usecase/units"
)

func TestTrackingKeys(t *testing.T) {
	t.Parallel()

	db := postgrestest.Open(t)
	ctx := t.Context()
	user := postgrestest.CreateUser(t, db, rand.Text()[:8]+"-tracking")
	unitService := units.NewService(postgres.NewUnitStore(db))
	s := tracking.NewService(postgres.NewTrackingKeyStore(db), unitService)

	unit, err := unitService.Create(ctx, domain.UnitInput{Name: rand.Text()[:8] + "-tracked"}, user)
	if err != nil {
		t.Fatal(err)
	}

	key, secret, err := s.Create(ctx, unit.ID, " Phone ", user)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(secret, tracking.KeyPrefix) || len(secret) != len(tracking.KeyPrefix)+43 || key.Label != "Phone" {
		t.Fatalf("key %+v, secret of %d characters", key, len(secret))
	}

	report, err := domain.ParseOsmAndReport(map[string][]string{"id": {secret}, "lat": {"52.5"}, "lon": {"13.4"}, "batt": {"50"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	found, err := s.Authenticate(ctx, secret)
	if err != nil || found.ID != key.ID || found.CreatedBy == nil || found.CreatedBy.ID != user.ID {
		t.Fatalf("Authenticate = %+v, %v", found, err)
	}

	if err := s.Report(ctx, found, report); err != nil {
		t.Fatal(err)
	}

	got, err := unitService.Get(ctx, unit.ID)
	if err != nil {
		t.Fatal(err)
	}

	if !got.HasPosition() || *got.Latitude != 52.5 || len(got.Attributes) != 1 || *got.UpdatedByID != user.ID {
		t.Errorf("unit after report: %+v", got)
	}

	keys, err := s.List(ctx, unit.ID)
	if err != nil || len(keys) != 1 || keys[0].LastUsedAt == nil || keys[0].CreatedBy.Username != user.Username {
		t.Fatalf("List = %+v, %v", keys, err)
	}

	if _, err := s.Authenticate(ctx, secret+"x"); !errors.Is(err, domain.ErrTrackingKeyNotFound) {
		t.Errorf("wrong key: err = %v", err)
	}

	if _, err := s.Delete(ctx, uuid.New(), key.ID); !errors.Is(err, domain.ErrTrackingKeyNotFound) {
		t.Errorf("delete through another unit: err = %v", err)
	}

	if _, err := s.Delete(ctx, unit.ID, key.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Authenticate(ctx, secret); !errors.Is(err, domain.ErrTrackingKeyNotFound) {
		t.Errorf("deleted key: err = %v", err)
	}
}

func TestTrackingKeysRefused(t *testing.T) {
	t.Parallel()

	db := postgrestest.Open(t)
	ctx := t.Context()
	s := tracking.NewService(postgres.NewTrackingKeyStore(db), units.NewService(postgres.NewUnitStore(db)))

	if _, _, err := s.Create(ctx, uuid.New(), "", nil); !errors.Is(err, domain.ErrUnitNotFound) {
		t.Errorf("missing unit: err = %v", err)
	}

	if _, err := s.List(ctx, uuid.New()); !errors.Is(err, domain.ErrUnitNotFound) {
		t.Errorf("list of a missing unit: err = %v", err)
	}

	for _, label := range []string{strings.Repeat("x", domain.MaxTrackingKeyLabelLength+1), "a\nb"} {
		if _, _, err := s.Create(ctx, uuid.New(), label, nil); !errors.Is(err, domain.ErrInvalidTrackingKey) {
			t.Errorf("label %q: err = %v", label, err)
		}
	}

	remote := domain.SyncRemote{ID: uuid.New(), Name: "remote", BaseURL: "https://remote.example", PollIntervalSec: 60, Enabled: true}
	postgrestest.CreateSyncRemote(t, db, &remote)

	id := uuid.New()
	if _, err := units.NewService(postgres.NewUnitStore(db)).UpsertSynced(ctx, remote.ID, id, domain.UnitInput{Name: rand.Text()[:8] + "-mirror"}); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.Create(ctx, id, "", nil); !errors.Is(err, domain.ErrUnitSynced) {
		t.Errorf("mirrored unit: err = %v", err)
	}
}
