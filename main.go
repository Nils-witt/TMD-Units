// Command go-unit-mangement serves the units, their FMS status and positions,
// with an embedded web UI.
package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"go-unit-mangement/frontend"
	"go-unit-mangement/internal/audit"
	"go-unit-mangement/internal/auth"
	"go-unit-mangement/internal/config"
	"go-unit-mangement/internal/database"
	"go-unit-mangement/internal/remotesync"
	"go-unit-mangement/internal/server"
	"go-unit-mangement/internal/serverid"
	"go-unit-mangement/internal/serverkey"
	"go-unit-mangement/internal/settings"
	"go-unit-mangement/internal/units"
	"go-unit-mangement/internal/version"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"

	"gorm.io/gorm"
)

func main() {
	// "server healthcheck" probes a running instance; the distroless image
	// has no curl or wget for Docker's HEALTHCHECK to use.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(); err != nil {
			fmt.Fprintln(os.Stderr, "unhealthy:", err)
			os.Exit(1)
		}

		return
	}

	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// healthcheck calls /api/health on the local server. It reads ADDR itself
// rather than through config.Load, which would also demand settings (such as
// the database URL) the probe has no use for.
func healthcheck() error {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}

	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("parse ADDR %q: %w", addr, err)
	}

	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// G704: the probe calls this server's own listen address, from its own ADDR.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/api/health", nil) //nolint:gosec // see above
	if err != nil {
		return err
	}

	resp, err := http.DefaultClient.Do(req) //nolint:gosec // see above
	if err != nil {
		return err
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %s", resp.Status)
	}

	return nil
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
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

	auditService := audit.NewService(db)
	unitService := units.NewService(db)
	startCleanups(ctx, cfg, authService, auditService, unitService)

	settingsService, err := settings.NewService(ctx, db)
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

	app := server.New(cfg, authService, oidcProvider, unitService, auditService, settingsService, syncManager)
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           app.Handler(frontend.Dist()),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)

	go func() {
		slog.Info("listening", "addr", cfg.Addr, "version", version.Version, "commit", version.Commit)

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

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	err = errors.Join(srv.Shutdown(shutdownCtx), app.CloseStreams(shutdownCtx))
	// ctx is done, so the sync workers are stopping too.
	<-syncDone

	return err
}

// newAuthService returns the auth service and makes sure an administrator
// exists, or explains in the log why none can be created yet.
func newAuthService(ctx context.Context, cfg *config.Config, db *gorm.DB) (*auth.Service, error) {
	jwtSecret := cfg.JWTSecret
	if len(jwtSecret) == 0 {
		jwtSecret = make([]byte, auth.MinJWTSecretLength)
		if _, err := rand.Read(jwtSecret); err != nil {
			return nil, err
		}

		slog.Warn("JWT_SECRET is not set; using a random key, so every sign-in ends when the server restarts")
	}

	authService, err := auth.NewService(db, cfg.SessionTTL, jwtSecret)
	if err != nil {
		return nil, err
	}

	created, err := authService.EnsureAdmin(ctx, cfg.AdminUsername, cfg.AdminPassword)
	switch {
	case created:
		slog.Info("no administrator existed; created ADMIN_USERNAME as one", "username", cfg.AdminUsername)
	case errors.Is(err, auth.ErrUsernameTaken):
		slog.Warn("no administrator exists and ADMIN_USERNAME belongs to an existing account, which is not promoted: choose an unused ADMIN_USERNAME", "username", cfg.AdminUsername)
	// With SSO, people can sign in without a local account, so ADMIN_PASSWORD
	// is optional there.
	case errors.Is(err, auth.ErrAdminPasswordRequired) && cfg.OIDC.AdminGroup != "":
		slog.Info("no administrator yet; members of OIDC_ADMIN_GROUP get the role at SSO sign-in", "group", cfg.OIDC.AdminGroup)
	case errors.Is(err, auth.ErrAdminPasswordRequired) && cfg.OIDCEnabled():
		slog.Warn("no administrator exists, so nobody can manage users: set OIDC_ADMIN_GROUP or ADMIN_PASSWORD")
	case err != nil:
		return nil, err
	}

	return authService, nil
}

// setupOIDC discovers the SSO provider, if configured, and lets authService
// accept OIDC access tokens, if configured. The provider is nil without SSO.
func setupOIDC(ctx context.Context, cfg *config.Config, authService *auth.Service) (*auth.OIDCProvider, error) {
	var (
		oidcProvider *auth.OIDCProvider
		err          error
	)

	if cfg.OIDCEnabled() {
		discoverCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		oidcProvider, err = auth.NewOIDCProvider(discoverCtx, cfg.OIDC)

		cancel()

		if err != nil {
			return nil, err
		}

		slog.Info("sso enabled", "issuer", cfg.OIDC.IssuerURL)
	}

	if cfg.OIDCAccessTokensEnabled() {
		discoverCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		accessTokens, err := auth.NewOIDCAccessTokens(discoverCtx, oidcProvider, cfg.OIDC)

		cancel()

		if err != nil {
			return nil, fmt.Errorf("init oidc access tokens: %w", err)
		}

		authService.SetOIDCAccessTokens(accessTokens)
		slog.Info("oidc access tokens accepted", "audiences", cfg.OIDC.AccessTokenAudiences, "extraIssuers", cfg.OIDC.AccessTokenIssuers)
	}

	return oidcProvider, nil
}

// startCleanups runs the hourly removal of expired sessions and of audit
// entries and position history past their retention, if one is set.
func startCleanups(ctx context.Context, cfg *config.Config, authService *auth.Service, auditService *audit.Service, unitService *units.Service) {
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

	serverUUID, err := serverid.EnsureServerUUID(keysDir)
	if err != nil {
		return nil, uuid.Nil, err
	}

	slog.Info("server identity", "uuid", serverUUID, "keysDir", keysDir)

	return serverKey, serverUUID, nil
}
