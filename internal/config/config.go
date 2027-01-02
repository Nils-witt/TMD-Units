// Package config reads the server configuration from environment variables
// (and an optional .env file), the only way to configure the server.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"

	"nilswitt.dev/tmd-kit/auth"
	"nilswitt.dev/tmd-kit/instance"
	"nilswitt.dev/tmd-kit/logging"
	"nilswitt.dev/tmd-kit/logout"
	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-kit/proxyauth"
	"nilswitt.dev/tmd-kit/tokens/tokenhttp"
)

// Config is the server configuration.
type Config struct {
	// Log is LOG_LEVEL and LOG_FORMAT.
	Log logging.Config

	// Addr is the listen address, host:port; an empty host listens on every
	// interface.
	Addr        string `env:"HTTP_ADDR"    envDefault:":8080"`
	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`

	// InstanceName labels this deployment in the UI (page title, header,
	// sign-in page). Empty means the UI shows the product name.
	InstanceName string `env:"INSTANCE_NAME"`

	// ProxyAuth accepts the client certificates a proxy verified. Its
	// TrustedProxies are also the reverse proxies whose X-Forwarded-For and
	// X-Real-IP headers are believed; empty means the headers are ignored.
	ProxyAuth proxyauth.Config

	// CORSAllowedOrigins are the origins ("scheme://host[:port]", lower
	// case once loaded) of other web apps allowed to call the API from the
	// browser, including the unit event WebSocket. Empty means same-origin
	// only.
	CORSAllowedOrigins []string `env:"CORS_ALLOWED_ORIGINS" envSeparator:","`

	// KeysDir holds this instance's server UUID and RSA key pair, which it
	// authenticates to sync remotes with (see
	// internal/infrastructure/remotesync). Both are generated on first
	// startup and must persist, or every remote has to register the new
	// identity.
	KeysDir string `env:"KEYS_DIR" envDefault:"./data/keys"`

	// AuditLogRetention is how long audit log entries are kept; zero keeps
	// them forever.
	AuditLogRetention time.Duration `env:"AUDIT_LOG_RETENTION" envDefault:"0"`
	// PositionHistoryRetention is how long unit position history entries are
	// kept; zero keeps them forever. Each unit's newest entry is always kept.
	PositionHistoryRetention time.Duration `env:"POSITION_HISTORY_RETENTION" envDefault:"0"`

	// OIDC is the identity provider everyone signs in at.
	OIDC OIDC

	// AuthFailures is RATE_LIMIT_AUTH_FAILURES_PER_MINUTE: how many
	// credentials a client address can try.
	AuthFailures auth.FailureConfig
	// Tokens limits the static tokens users issue (TOKEN_*).
	Tokens tokenhttp.Config

	// Logout shares the provider's back-channel logouts with the other
	// services.
	Logout Logout

	// Discovery announces this server on the message broker and hands
	// API tokens to the other services.
	Discovery Discovery

	// Instance is this server's part in a stack with read-only caches.
	Instance instance.Config

	// Renamed lists the variables of earlier versions that are still set,
	// each with what replaced it. They are not read.
	Renamed []string `env:"-"`
}

// OIDC configures the identity provider: the public client the web UI signs
// in with (authorization code flow with PKCE), and the access tokens
// accepted as bearer tokens, with tmd-kit's variable names.
type OIDC struct {
	oidcauth.Config

	// Scopes is what the web UI asks the provider for.
	Scopes []string `env:"OIDC_SCOPES" envSeparator:" " envDefault:"openid profile email offline_access"`
	// AdminGroup, when set, makes the provider the source of truth for the
	// administrator role: on every request with a token that lists groups,
	// the account is an administrator exactly if it is in this group. Empty
	// leaves the role to the administrators in the app.
	AdminGroup string `env:"ADMIN_GROUP"`
}

// Issuers are every issuer whose access tokens are accepted: the primary,
// the trusted and the read-only ones.
func (o OIDC) Issuers() []string {
	return slices.Concat([]string{o.Issuer}, o.TrustedIssuers, o.ReadOnlyIssuers)
}

// Logout shares the provider's back-channel logouts with the other services
// over RabbitMQ (Discovery.AMQPURL). Without AMQP_URL they stay on this
// server.
type Logout struct {
	Exchange string `env:"AMQP_LOGOUT_EXCHANGE" envDefault:"oidc.logout"`
	Queue    string `env:"AMQP_LOGOUT_QUEUE"    envDefault:"oidc.logout.units"`
	// Retention is how long a logout is remembered: longer than the
	// access tokens and offline passes it revokes live.
	Retention time.Duration `env:"OIDC_LOGOUT_RETENTION" envDefault:"48h"`
}

// renamedVars are the variables earlier versions read, with what replaced
// them. Most are optional, so a deployment that still sets one would
// otherwise run without them and without a word.
var renamedVars = map[string]string{ //nolint:gosec // G101: variable names, not credentials
	"ADDR":                       "HTTP_ADDR",
	"OIDC_ISSUER_URL":            "OIDC_ISSUER",
	"OIDC_ACCESS_TOKEN_AUDIENCE": "OIDC_AUDIENCE",
	"OIDC_ACCESS_TOKEN_ISSUERS":  "OIDC_TRUSTED_ISSUERS or OIDC_READONLY_ISSUERS",
	"OIDC_ADMIN_GROUP":           "ADMIN_GROUP",
	"OIDC_EXTRA_SCOPES":          "OIDC_SCOPES, the full list",
	"OIDC_CLIENT_SECRET":         "nothing: the web UI is a public client",
	"OIDC_REDIRECT_URL":          "nothing: the web UI's redirect URI is <origin>/callback",
	"OIDC_DISPLAY_NAME":          "nothing: sign-in is OIDC only",
	"ADMIN_USERNAME":             "nothing: sign-in is OIDC only, use ADMIN_GROUP",
	"ADMIN_PASSWORD":             "nothing: sign-in is OIDC only, use ADMIN_GROUP",
	"SESSION_TTL":                "nothing: the provider's tokens set the session",
	"COOKIE_SECURE":              "nothing: there are no cookies",
	"JWT_SECRET":                 "nothing: API tokens are tmd-kit's, stored hashed",
}

// Load reads the configuration from the environment and validates it. An
// envFile that exists (".env" for local development) fills in the variables
// the environment doesn't set.
func Load(envFile string) (*Config, error) {
	if envFile != "" {
		if err := godotenv.Load(envFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("load %s: %w", envFile, err)
		}
	}

	return load(env.ToMap(os.Environ()))
}

// load reads the configuration from environ, so tests needn't touch the
// process environment.
func load(environ map[string]string) (*Config, error) {
	c, err := env.ParseAsWithOptions[Config](env.Options{Environment: environ})
	if err != nil {
		return nil, fmt.Errorf("parse environment: %w", err)
	}

	c.normalize()
	c.Renamed = renamedIn(environ)

	if err := c.Validate(); err != nil {
		return nil, err
	}

	return &c, nil
}

func (c *Config) normalize() {
	c.Addr = strings.TrimSpace(c.Addr)
	c.InstanceName = strings.TrimSpace(c.InstanceName)
	c.CORSAllowedOrigins = trimList(c.CORSAllowedOrigins)

	o := &c.OIDC
	o.Issuer = strings.TrimSpace(o.Issuer)
	o.ClientID = strings.TrimSpace(o.ClientID)
	o.Audience = strings.TrimSpace(o.Audience)
	o.GroupsClaim = strings.TrimSpace(o.GroupsClaim)
	o.TrustedIssuers = trimList(o.TrustedIssuers)
	o.ReadOnlyIssuers = trimList(o.ReadOnlyIssuers)
	o.Scopes = strings.Fields(strings.Join(o.Scopes, " "))
	o.AdminGroup = strings.TrimSpace(o.AdminGroup)

	c.Logout.Exchange = strings.TrimSpace(c.Logout.Exchange)
	c.Logout.Queue = strings.TrimSpace(c.Logout.Queue)

	d := &c.Discovery
	d.AMQPURL = strings.TrimSpace(d.AMQPURL)
	d.Secret = strings.TrimSpace(d.Secret)
	d.URL = strings.TrimSpace(d.URL)
	d.Clients = trimList(d.Clients)
}

// Validate rejects a configuration the server can't start with, before it
// touches the database or the keys directory. It normalizes the CORS
// origins.
func (c *Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.Addr); err != nil {
		return fmt.Errorf("HTTP_ADDR %q must be host:port, e.g. :8080: %w", c.Addr, err)
	}

	for name, d := range map[string]time.Duration{"AUDIT_LOG_RETENTION": c.AuditLogRetention, "POSITION_HISTORY_RETENTION": c.PositionHistoryRetention} {
		if d < 0 {
			return fmt.Errorf("%s %s is negative", name, d)
		}
	}

	origins, err := normalizeOrigins(c.CORSAllowedOrigins)
	if err != nil {
		return fmt.Errorf("invalid CORS_ALLOWED_ORIGINS: %w", err)
	}

	c.CORSAllowedOrigins = origins

	if err := c.ProxyAuth.Validate(); err != nil {
		return err //nolint:wrapcheck // names the variable
	}

	if err := c.OIDC.validate(); err != nil {
		return err
	}

	if err := c.Logout.validate(); err != nil {
		return err
	}

	for _, validate := range []func() error{c.OIDC.Validate, c.validateRetention, c.AuthFailures.Validate, c.Tokens.Validate, c.Instance.Validate} {
		if err := validate(); err != nil {
			return err
		}
	}

	// A cache must start without the provider. The keys directory is as
	// private as the cached documents need to be.
	if c.Instance.ReadOnly() && c.OIDC.CacheDir == "" {
		c.OIDC.CacheDir = filepath.Join(c.KeysDir, "oidc")
	}

	return c.Discovery.validate()
}

// validateRetention checks that logouts outlast the access tokens.
func (c *Config) validateRetention() error {
	return logout.CheckRetention(c.Logout.Retention, c.OIDC.MaxTokenLifetime) //nolint:wrapcheck // names the variable
}

func (o OIDC) validate() error {
	if !strings.Contains(" "+strings.Join(o.Scopes, " ")+" ", " openid ") {
		return errors.New("OIDC_SCOPES must include openid")
	}

	if o.GroupsClaim == "" {
		return errors.New("OIDC_GROUPS_CLAIM must not be empty")
	}

	if o.DiscoveryTimeout <= 0 {
		return fmt.Errorf("OIDC_DISCOVERY_TIMEOUT %s must be positive", o.DiscoveryTimeout)
	}

	return nil
}

func (l Logout) validate() error {
	if l.Retention <= 0 {
		return fmt.Errorf("OIDC_LOGOUT_RETENTION %s must be positive", l.Retention)
	}

	if l.Exchange == "" || l.Queue == "" {
		return errors.New("AMQP_LOGOUT_EXCHANGE and AMQP_LOGOUT_QUEUE must not be empty")
	}

	return nil
}

// renamedIn returns the renamed variables environ still sets, each with
// what replaced it, sorted.
func renamedIn(environ map[string]string) []string {
	var found []string

	for old, now := range renamedVars {
		if _, ok := environ[old]; ok {
			found = append(found, old+" (now "+now+")")
		}
	}

	slices.Sort(found)

	return found
}

// normalizeOrigins checks web origins such as https://maps.example.com and
// returns them in lower case without a trailing slash. Wildcards are
// rejected: the API would then answer any site.
func normalizeOrigins(items []string) ([]string, error) {
	var origins []string

	for _, item := range items {
		u, err := url.Parse(item)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			strings.Contains(u.Host, "*") || (u.Path != "" && u.Path != "/") ||
			u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return nil, fmt.Errorf("%q is not an origin like https://maps.example.com", item)
		}

		origins = append(origins, strings.ToLower(u.Scheme+"://"+u.Host))
	}

	return origins, nil
}

// trimList trims whitespace around each entry and drops blank ones.
func trimList(items []string) []string {
	var out []string

	for _, it := range items {
		if it = strings.TrimSpace(it); it != "" {
			out = append(out, it)
		}
	}

	return out
}
