package main

import (
	"context"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-kit/instance"
	"nilswitt.dev/tmd-kit/logout"
	"nilswitt.dev/tmd-kit/replica"
	"nilswitt.dev/tmd-kit/serverid"
	"nilswitt.dev/tmd-kit/serverkey"

	"nilswitt.dev/tmd-units/internal/config"
	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
	"nilswitt.dev/tmd-units/internal/usecase/settings"
	"nilswitt.dev/tmd-units/internal/usecase/units"
)

const eventTimeout = 20 * time.Second

// testStack is the part of a stack this server needs: the API's keys and its
// list of caches.
type testStack struct {
	cfg        instance.Config
	id, public string
}

func newTestStack(t *testing.T, role instance.Role, caches func() []replica.Instance) testStack {
	t.Helper()

	keys := t.TempDir()

	id, _, err := serverid.EnsureServerUUID(keys)
	if err != nil {
		t.Fatal(err)
	}

	key, err := serverkey.EnsureLoadPrivateKey(keys)
	if err != nil {
		t.Fatal(err)
	}

	public, err := serverkey.PublicKeyPEM(key)
	if err != nil {
		t.Fatal(err)
	}

	api, err := replica.NewHandler(nil, replica.HandlerOptions{
		ID:        id.String(),
		PublicKey: func(context.Context, string) (*rsa.PublicKey, error) { return nil, nil }, //nolint:nilnil // unknown
		Directory: &replica.Directory{Key: key, Instances: func(context.Context) ([]replica.Instance, error) { return caches(), nil }},
	})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.StripPrefix(instance.Path, api))
	t.Cleanup(srv.Close)

	return testStack{
		cfg: instance.Config{Role: role, KeysDir: keys, APIURL: srv.URL, AllowHTTP: true},
		id:  id.String(), public: public,
	}
}

// startNode prepares a database of its own for cfg and runs the node.
func startNode(t *testing.T, name string, cfg instance.Config) (*pgxpool.Pool, *instance.Node, *units.Service) {
	t.Helper()

	db := postgrestest.OpenOwn(t, name)
	arrived := &follower{}

	node, err := openNode(t.Context(), db, cfg, arrived)
	if err != nil {
		t.Fatal(err)
	}

	service := units.NewService(postgres.NewUnitStore(db))

	settingsService, err := settings.NewService(t.Context(), postgres.NewSettingsStore(db))
	if err != nil {
		t.Fatal(err)
	}

	work := &background{
		cfg: &config.Config{Instance: cfg}, node: node, arrived: arrived, units: service, settings: settingsService,
		logouts: logout.New(logout.Deps{Origin: logoutOrigin, Store: postgres.NewProviderLogoutStore(db), Retention: time.Hour}),
	}

	ctx, cancel := context.WithCancel(t.Context())
	if !cfg.ReadOnly() {
		// Only the log: the rest needs the accounts and sync remotes.
		work.running.Go(func() { node.Run(ctx) })
	} else if err := work.start(ctx); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { cancel(); work.wait() })

	return db, node, service
}

func nextEvent(t *testing.T, events <-chan domain.Event) domain.Event {
	t.Helper()

	select {
	case ev := <-events:
		return ev
	case <-time.After(eventTimeout):
		t.Fatal("no event arrived")
		return domain.Event{}
	}
}

func TestCache_FollowsTheCloudAndTellsItsClients(t *testing.T) {
	t.Parallel()
	postgrestest.Skip(t)

	var cache testStack

	cloud := newTestStack(t, instance.RoleCloud, func() []replica.Instance {
		return []replica.Instance{{Name: "ELW 1", ServerID: cache.id, PublicKey: cache.public}}
	})
	cache = newTestStack(t, instance.RoleCache, func() []replica.Instance { return nil })

	cloudDB, node, cloudUnits := startNode(t, "units_cloud", cloud.cfg)

	srv := httptest.NewServer(node.Handler())
	t.Cleanup(srv.Close)

	public := filepath.Join(t.TempDir(), "cloud.pem")
	if err := os.WriteFile(public, []byte(cloud.public), 0o600); err != nil {
		t.Fatal(err)
	}

	user := postgrestest.CreateUser(t, cloudDB, "anna")

	cloudAudit := audit.NewService(postgres.NewAuditStore(cloudDB))
	cloudAudit.Record(t.Context(), audit.Entry{Action: audit.ActionTokenCreate, TargetType: audit.TargetToken})
	cloudAudit.Record(t.Context(), audit.Entry{Action: audit.ActionUnitCreate, TargetType: audit.TargetUnit})

	cache.cfg.CloudURL, cache.cfg.CloudServerID, cache.cfg.CloudPublicKeyFile = srv.URL, cloud.id, public
	cacheDB, _, cacheUnits := startNode(t, "units_cache", cache.cfg)

	events, cancel := cacheUnits.Subscribe()
	defer cancel()

	unit, err := cloudUnits.Create(t.Context(), domain.UnitInput{Name: "RTW 1"}, user)
	if err != nil {
		t.Fatal(err)
	}

	if ev := nextEvent(t, events); ev.Type != domain.EventCreated || ev.ID != unit.ID || ev.Unit.CreatedBy == nil {
		t.Errorf("after a create: %+v", ev)
	}

	pos := &domain.Position{Latitude: 50, Longitude: 7, Timestamp: time.Now()}
	if _, err := cloudUnits.SetPosition(t.Context(), unit.ID, pos, user); err != nil {
		t.Fatal(err)
	}

	if ev := nextEvent(t, events); ev.Type != domain.EventUpdated || ev.Unit.Latitude == nil {
		t.Errorf("after a position: %+v", ev)
	}

	if _, _, err := cloudUnits.Notify(t.Context(), unit.ID, domain.NotificationInput{
		Kind: domain.NotificationMissionUpdate, Title: new("Fire"), ReferenceID: new("E-1"),
		Changed: []domain.NotificationField{domain.NotificationFieldType, domain.NotificationFieldAddress},
	}, user); err != nil {
		t.Fatal(err)
	}

	if ev := nextEvent(t, events); ev.Type != domain.EventNotification || ev.ID != unit.ID || ev.Notification.Unit.Name != "RTW 1" ||
		ev.Notification.Kind != domain.NotificationMissionUpdate || len(ev.Notification.Changed) != 2 {
		t.Errorf("after a notification: %+v", ev)
	}

	if _, err := cloudUnits.Delete(t.Context(), unit.ID); err != nil {
		t.Fatal(err)
	}

	if ev := nextEvent(t, events); ev.Type != domain.EventDeleted || ev.ID != unit.ID {
		t.Errorf("after a delete: %+v", ev)
	}

	checkAudit(t, cacheDB)
}

// checkAudit makes sure that what the audit log says about tokens stayed at
// the cloud.
func checkAudit(t *testing.T, db *pgxpool.Pool) {
	t.Helper()

	entries, err := audit.NewReadOnlyService(postgres.NewAuditStore(db)).List(t.Context(), audit.Filter{})
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 || entries[0].TargetType != audit.TargetUnit {
		t.Errorf("the cache has the audit entries %+v", entries)
	}
}

func TestReplicated_DoesNotRepeatWhatIsKnown(t *testing.T) {
	t.Parallel()

	db := postgrestest.OpenOwn(t, "units_known")
	user := postgrestest.CreateUser(t, db, "ben")
	service := units.NewService(postgres.NewUnitStore(db))

	unit, err := service.Create(t.Context(), domain.UnitInput{Name: "RTW 2"}, user)
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := service.Notify(t.Context(), unit.ID, domain.NotificationInput{
		Kind: domain.NotificationAlarm, Title: new("Old"), Latitude: new(50.0), Longitude: new(7.0),
	}, user); err != nil {
		t.Fatal(err)
	}

	r, err := units.NewReplicated(t.Context(), service)
	if err != nil {
		t.Fatal(err)
	}

	events, cancel := service.Subscribe()
	defer cancel()

	if err := r.PublishUnits(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := r.PublishNotifications(t.Context()); err != nil {
		t.Fatal(err)
	}

	select {
	case ev := <-events:
		t.Errorf("published %+v, though nothing changed", ev)
	default:
	}
}
