// Command units serves the units, their FMS status and positions,
// with an embedded web UI.
package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/health"
	"nilswitt.dev/tmd-kit/logging"
	"nilswitt.dev/tmd-kit/serverid"
	"nilswitt.dev/tmd-kit/serverkey"
	"nilswitt.dev/tmd-units/frontend"
	"nilswitt.dev/tmd-units/internal/config"
	httpdelivery "nilswitt.dev/tmd-units/internal/delivery/http"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-units/internal/infrastructure/remotesync"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
	"nilswitt.dev/tmd-units/internal/usecase/settings"
	"nilswitt.dev/tmd-units/internal/usecase/units"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	// "units healthcheck" probes a running instance; the distroless image
	// has no curl or wget for Docker's HEALTHCHECK to use.
	if len(os.Args) > 1 && os.Args[1] == health.CommandName {
		os.Exit(health.Command(os.Stderr, "ADDR", ":8080"))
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

	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	if err := postgres.Migrate(ctx, db); err != nil {
		return err
	}

	authService, err := newAuthService(ctx, cfg, db)
	if err != nil {
		return err
	}

	oidcProvider, err := setupOIDC(ctx, cfg, authService)
	if err != nil {
		return err
	}

	auditService := audit.NewService(postgres.NewAuditStore(db))
	unitService := units.NewService(postgres.NewUnitStore(db))
	startCleanups(ctx, cfg, authService, auditService, unitService)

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

	syncDone := make(chan struct{})
	go func() {
		defer close(syncDone)

		syncManager.Run(ctx)
	}()

	ready, status := newProbes(db, serverUUID, cfg.InstanceName)

	app := httpdelivery.New(cfg, authService, oidcProvider, unitService, auditService, settingsService, syncManager)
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
	// ctx is done, so the sync workers are stopping too.
	<-syncDone

	return err
}

// newProbes returns the readiness probe, ready while the database answers,
// and the status, both naming the instance by its server UUID as the tile
// server does.
func newProbes(db *pgxpool.Pool, serverUUID uuid.UUID, instanceName string) (*health.Readiness, *health.Status) {
	ready := health.NewReadiness(serverUUID.String(), health.Check{Name: "database", Check: db.Ping})
	status := health.NewStatus(buildinfo.Get(), serverUUID.String()).
		With("instance_name", func(context.Context) any { return instanceName })

	return ready, status
}

// newAuthService returns the auth service and makes sure an administrator
// exists, or explains in the log why none can be created yet.
func newAuthService(ctx context.Context, cfg *config.Config, db *pgxpool.Pool) (*accounts.Service, error) {
	jwtSecret := []byte(cfg.JWTSecret)
	if len(jwtSecret) == 0 {
		jwtSecret = make([]byte, accounts.MinJWTSecretLength)
		if _, err := rand.Read(jwtSecret); err != nil {
			return nil, err
		}

		slog.Warn("JWT_SECRET is not set; using a random key, so every sign-in ends when the server restarts")
	}

	authService, err := accounts.NewService(db, cfg.SessionTTL, jwtSecret)
	if err != nil {
		return nil, err
	}

	created, err := authService.EnsureAdmin(ctx, cfg.AdminUsername, cfg.AdminPassword)
	switch {
	case created:
		slog.Info("no administrator existed; created ADMIN_USERNAME as one", "username", cfg.AdminUsername)
	case errors.Is(err, accounts.ErrUsernameTaken):
		slog.Warn("no administrator exists and ADMIN_USERNAME belongs to an existing account, which is not promoted: choose an unused ADMIN_USERNAME", "username", cfg.AdminUsername)
	// With SSO, people can sign in without a local account, so ADMIN_PASSWORD
	// is optional there.
	case errors.Is(err, accounts.ErrAdminPasswordRequired) && cfg.OIDC.AdminGroup != "":
		slog.Info("no administrator yet; members of OIDC_ADMIN_GROUP get the role at SSO sign-in", "group", cfg.OIDC.AdminGroup)
	case errors.Is(err, accounts.ErrAdminPasswordRequired) && cfg.OIDCEnabled():
		slog.Warn("no administrator exists, so nobody can manage users: set OIDC_ADMIN_GROUP or ADMIN_PASSWORD")
	case err != nil:
		return nil, err
	}

	return authService, nil
}

// setupOIDC discovers the SSO provider, if configured, and lets authService
// accept OIDC access tokens, if configured. The provider is nil without SSO.
func setupOIDC(ctx context.Context, cfg *config.Config, authService *accounts.Service) (*oidc.Provider, error) {
	var (
		oidcProvider *oidc.Provider
		err          error
	)

	if cfg.OIDCEnabled() {
		discoverCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		oidcProvider, err = oidc.NewProvider(discoverCtx, cfg.OIDC)

		cancel()

		if err != nil {
			return nil, err
		}

		slog.Info("sso enabled", "issuer", cfg.OIDC.IssuerURL)
	}

	if cfg.OIDCAccessTokensEnabled() {
		discoverCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		accessTokens, err := oidc.NewAccessTokens(discoverCtx, cfg.OIDC)

		cancel()

		if err != nil {
			return nil, err
		}

		authService.SetOIDCAccessTokens(accessTokens)
		slog.Info("oidc access tokens accepted", "audience", cfg.OIDC.AccessTokenAudience, "extraIssuers", cfg.OIDC.AccessTokenIssuers)
	}

	return oidcProvider, nil
}

// startCleanups runs the hourly removal of expired sessions and of audit
// entries and position history past their retention, if one is set.
func startCleanups(ctx context.Context, cfg *config.Config, authService *accounts.Service, auditService *audit.Service, unitService *units.Service) {
	go authService.CleanupExpiredSessions(ctx, time.Hour)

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
