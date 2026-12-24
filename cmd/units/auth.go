package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-kit/logout"
	"nilswitt.dev/tmd-kit/logoutbus"
	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-kit/proxyauth"

	"nilswitt.dev/tmd-units/internal/config"
	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// logoutOrigin names this server in the logouts it announces.
const logoutOrigin = "units"

// authn is what signing in at the OpenID provider needs on this server.
type authn struct {
	accessTokens *oidc.AccessTokens
	logouts      *logout.Service
	// certificates are the client certificates a proxy verified.
	certificates auth.Certificates
	// providerOrigins are where the web UI fetches the discovery document
	// from and redeems and renews its tokens: the CSP must let it connect
	// there. The authorization and end-session endpoints are navigations,
	// not fetches.
	providerOrigins []string
}

// setupOIDC discovers the OpenID providers, lets authService accept their
// access tokens and starts the back-channel logouts, which revoke them.
func setupOIDC(ctx context.Context, cfg *config.Config, db *pgxpool.Pool, authService *accounts.Service) (authn, error) {
	discoveryCtx, cancel := context.WithTimeout(ctx, cfg.OIDC.DiscoveryTimeout)
	defer cancel()

	verifier, err := oidcauth.New(discoveryCtx, cfg.OIDC.Options())
	if err != nil {
		return authn{}, fmt.Errorf("init oidc verifier: %w", err)
	}

	// No other origins: those of CORS_ALLOWED_ORIGINS call the API with tokens,
	// and must not write in the name of whoever's certificate the browser holds.
	certificates, err := proxyauth.New(cfg.ProxyAuth, nil)
	if err != nil {
		return authn{}, fmt.Errorf("init client certificates: %w", err)
	}

	logouts, err := startLogouts(ctx, cfg, verifier, db)
	if err != nil {
		return authn{}, err
	}

	accessTokens := oidc.NewAccessTokens(verifier, cfg.OIDC.Issuers(), cfg.OIDC.Options().GroupsClaim, cfg.OIDC.AdminGroup)
	authService.SetOIDCAccessTokens(accessTokens, logouts)

	slog.Info("oidc access tokens accepted", "issuer", cfg.OIDC.Issuer, "audience", cfg.OIDC.Options().Audience,
		"trustedIssuers", cfg.OIDC.TrustedIssuers, "readOnlyIssuers", cfg.OIDC.ReadOnlyIssuers)

	e := verifier.Endpoints()

	return authn{
		accessTokens:    accessTokens,
		logouts:         logouts,
		certificates:    auth.Certificates{Authenticator: certificates, Match: cfg.ProxyAuth.Match},
		providerOrigins: origins(e.Issuer, e.TokenEndpoint, e.UserinfoEndpoint),
	}, nil
}

// startLogouts loads the logouts still in effect and keeps them in sync until
// ctx is done; with an AMQP URL it also shares them with the other services.
// verifier checks the back-channel logout tokens sent to this server. Open
// event streams are not ended by a logout: they stay until they reconnect,
// when the revoked token fails.
func startLogouts(ctx context.Context, cfg *config.Config, verifier logout.TokenVerifier, db *pgxpool.Pool) (*logout.Service, error) {
	deps := logout.Deps{
		Origin:    logoutOrigin,
		Verifier:  verifier,
		Store:     postgres.NewProviderLogoutStore(db),
		Retention: cfg.Logout.Retention,
	}

	var bus *logoutbus.Bus

	switch {
	case cfg.Instance.ReadOnly():
		// The cloud's logouts arrive with the replicated data.
	case cfg.Discovery.AMQPURL != "":
		bus = logoutbus.New(logoutbus.Options{
			URL: cfg.Discovery.AMQPURL, Exchange: cfg.Logout.Exchange, Queue: cfg.Logout.Queue, Name: "tmd-units " + cfg.InstanceName,
		})
		deps.Broadcast = bus
	default:
		slog.Warn("no AMQP_URL is set, so back-channel logouts are not shared with the other services")
	}

	logouts := logout.New(deps)

	loadCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if err := logouts.Load(loadCtx); err != nil {
		return nil, fmt.Errorf("load provider logouts: %w", err)
	}

	if cfg.Instance.ReadOnly() {
		// Run would delete the expired ones, which are the cloud's.
		return logouts, nil
	}

	go logouts.Run(ctx)

	if bus != nil {
		go bus.Run(ctx, logouts.Receive)
	}

	return logouts, nil
}

// origins returns the distinct origins of urls, skipping any that is not an
// absolute URL or would break the CSP header.
func origins(urls ...string) []string {
	var out []string

	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" || u.Host == "" || strings.ContainsAny(u.Host, " ;,'\"") {
			continue
		}

		origin := u.Scheme + "://" + u.Host
		if !slices.Contains(out, origin) {
			out = append(out, origin)
		}
	}

	return out
}
