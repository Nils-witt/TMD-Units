// Command units serves the units, their FMS status and positions,
// with an embedded web UI.
package main

import (
	"context"
	"crypto/rsa"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/configlog"
	"nilswitt.dev/tmd-kit/health"
	"nilswitt.dev/tmd-kit/instance"
	"nilswitt.dev/tmd-kit/logging"
	"nilswitt.dev/tmd-kit/serverid"
	"nilswitt.dev/tmd-kit/serverkey"
	"nilswitt.dev/tmd-kit/tokens/apitoken"
	"nilswitt.dev/tmd-units/frontend"
	"nilswitt.dev/tmd-units/internal/config"
	httpdelivery "nilswitt.dev/tmd-units/internal/delivery/http"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-units/internal/infrastructure/remotesync"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
	"nilswitt.dev/tmd-units/internal/usecase/settings"
	"nilswitt.dev/tmd-units/internal/usecase/tracking"
	"nilswitt.dev/tmd-units/internal/usecase/units"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	// "units healthcheck" probes a running instance; the distroless image
	// has no curl or wget for Docker's HEALTHCHECK to use.
	if len(os.Args) > 1 && os.Args[1] == health.CommandName {
		os.Exit(health.Command(os.Stderr, "HTTP_ADDR", ":8080"))
	}

	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(".env")
	if err != nil {
		return err
	}

	slog.SetDefault(logging.New(os.Stderr, cfg.Log))

	configlog.Log[config.Config](slog.Default(), configUnset)
	warnRenamed(cfg)

	arrived := &follower{}

	db, node, err := openDatabase(ctx, cfg, arrived)
	if err != nil {
		return err
	}
	defer db.Close()

	apiTokens := apitoken.New(db, accounts.TokenService, slog.Default())
	authService := accounts.NewService(db, apiTokens)
	authService.SetReadOnly(cfg.Instance.ReadOnly())

	authn, err := setupOIDC(ctx, cfg, db, authService)
	if err != nil {
		return err
	}

	auditService := newAudit(cfg, db)
	unitService := units.NewService(postgres.NewUnitStore(db))

	settingsService, err := settings.NewService(ctx, postgres.NewSettingsStore(db))
	if err != nil {
		return err
	}

	serverKey, serverUUID, err := loadIdentity(cfg.KeysDir)
	if err != nil {
		return err
	}

	if err := startDiscovery(ctx, cfg.Discovery, authService, auditService, cfg.InstanceName); err != nil {
		return err
	}

	syncManager := remotesync.NewManager(db, unitService, serverKey, serverUUID)

	work := &background{
		cfg: cfg, node: node, arrived: arrived,
		auth: authService, audit: auditService, units: unitService, settings: settingsService, sync: syncManager, logouts: authn.logouts,
	}
	if err := work.start(ctx); err != nil {
		return err
	}

	ready, status := newProbes(db, serverUUID, cfg.InstanceName, node)

	app := httpdelivery.New(cfg, httpdelivery.Deps{
		Auth: authService, Certificates: authn.certificates, APITokens: apiTokens, AccessTokens: authn.accessTokens, Logouts: authn.logouts, ProviderOrigins: authn.providerOrigins,
		Units: unitService, Audit: auditService, Settings: settingsService, Sync: syncManager,
		Tracking: tracking.NewService(postgres.NewTrackingKeyStore(db), unitService),
		Replica:  node.Handler(),
	})
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           app.Handler(frontend.Dist(), ready, status),
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelError),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)

	go func() {
		build := buildinfo.Get()
		slog.Info("listening", "addr", cfg.Addr, "version", build.Version, "commit", build.Commit)

		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}

		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	ready.Drain()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	err = errors.Join(srv.Shutdown(shutdownCtx), app.CloseStreams(shutdownCtx))
	// ctx is done, so the background work is stopping too.
	work.wait()

	return err
}

// openDatabase connects to the database, migrates it and prepares it for this
// server's instance role. The caller closes it.
func openDatabase(ctx context.Context, cfg *config.Config, arrived *follower) (*pgxpool.Pool, *instance.Node, error) {
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}

	var node *instance.Node

	if err = postgres.Migrate(ctx, db); err == nil {
		node, err = openNode(ctx, db, cfg.Instance, arrived)
	}

	if err != nil {
		db.Close()
		return nil, nil, err
	}

	return db, node, nil
}

func newAudit(cfg *config.Config, db *pgxpool.Pool) *audit.Service {
	store := postgres.NewAuditStore(db)
	if cfg.Instance.ReadOnly() {
		return audit.NewReadOnlyService(store)
	}

	return audit.NewService(store)
}

// newProbes returns the readiness probe, ready while the database answers,
// and the status, both naming the instance by its server UUID as the tile
// server does.
func newProbes(db *pgxpool.Pool, serverUUID uuid.UUID, instanceName string, node *instance.Node) (*health.Readiness, *health.Status) {
	ready := health.NewReadiness(serverUUID.String(), health.Check{Name: "database", Check: db.Ping})
	status := health.NewStatus(buildinfo.Get(), serverUUID.String()).
		With("instance_name", func(context.Context) any { return instanceName }).
		With("replica", node.StatusFields)

	return ready, status
}

// configUnset describes in the startup log what an unset variable without a
// default stands for.
var configUnset = map[string]string{
	"OIDC_AUDIENCE":            "OIDC_CLIENT_ID",
	"AMQP_URL":                 "back-channel logouts not shared",
	"SERVICE_DISCOVERY_SECRET": "service discovery off",
}

// warnRenamed logs the configuration that is set but no longer read, so an
// upgrade doesn't silently drop it.
func warnRenamed(cfg *config.Config) {
	for _, r := range cfg.Renamed {
		slog.Warn("ignored environment variable", "variable", r)
	}

	if cfg.OIDC.AdminGroup == "" {
		slog.Warn("ADMIN_GROUP is not set, so the provider's groups make nobody an administrator; only existing administrators can grant the role")
	}
}

// startCleanups runs the hourly removal of audit entries and position
// history past their retention, if one is set.
func startCleanups(ctx context.Context, cfg *config.Config, auditService *audit.Service, unitService *units.Service) {
	if cfg.AuditLogRetention > 0 {
		go auditService.Cleanup(ctx, cfg.AuditLogRetention, time.Hour)
	}

	if cfg.PositionHistoryRetention > 0 {
		go unitService.CleanupHistory(ctx, cfg.PositionHistoryRetention, time.Hour)
	}
}

// loadIdentity loads this instance's key pair and UUID from keysDir, creating
// them on first start: its identity towards the instances it syncs from.
func loadIdentity(keysDir string) (*rsa.PrivateKey, uuid.UUID, error) {
	serverKey, err := serverkey.EnsureLoadPrivateKey(keysDir)
	if err != nil {
		return nil, uuid.Nil, err
	}

	serverUUID, replaced, err := serverid.EnsureServerUUID(keysDir)
	if err != nil {
		return nil, uuid.Nil, err
	}

	// Every sync remote still knows this instance by the old UUID and
	// rejects its tokens until the key is registered under the new one.
	if replaced != uuid.Nil {
		slog.Warn("replaced legacy server uuid with a UUIDv7; on every remote this server syncs from, re-register its public key as an API key under the new id",
			"old_server_uuid", replaced, "server_uuid", serverUUID)
	}

	slog.Info("server identity", "uuid", serverUUID, "keysDir", keysDir)

	return serverKey, serverUUID, nil
}
