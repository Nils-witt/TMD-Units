// Package config reads the server configuration from environment variables
// (and an optional .env file), the only way to configure the server.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"

	"nilswitt.dev/tmd-kit/logging"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
	"nilswitt.dev/tmd-units/internal/infrastructure/oidc"
)

// Config is the server configuration.
type Config struct {
	// Log is LOG_LEVEL and LOG_FORMAT.
	Log logging.Config

	// Addr is the listen address, host:port; an empty host listens on every
	// interface.
	Addr        string        `env:"ADDR"         envDefault:":8080"`
	DatabaseURL string        `env:"DATABASE_URL,required,notEmpty"`
	SessionTTL  time.Duration `env:"SESSION_TTL"  envDefault:"24h"`
	// JWTSecret signs access tokens. Empty means main generates a random
	// one, so tokens stop working when the server restarts.
	JWTSecret string `env:"JWT_SECRET"`
	// CookieSecure marks the short-lived SSO sign-in cookie as HTTPS-only.
	CookieSecure bool `env:"COOKIE_SECURE" envDefault:"false"`

	// InstanceName labels this deployment in the UI (page title, header,
	// login page). Empty means the UI shows the product name.
	InstanceName string `env:"INSTANCE_NAME"`

	// TrustedProxies are the reverse proxies whose X-Forwarded-For and
	// X-Real-IP headers are believed. Empty means the headers are ignored.
	TrustedProxies Prefixes `env:"TRUSTED_PROXIES"`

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

	// Initial admin account, created on startup if no administrator exists.
	AdminUsername string `env:"ADMIN_USERNAME" envDefault:"admin"`
	AdminPassword string `env:"ADMIN_PASSWORD"`

	// AuditLogRetention is how long audit log entries are kept; zero keeps
	// them forever.
	AuditLogRetention time.Duration `env:"AUDIT_LOG_RETENTION" envDefault:"0"`
	// PositionHistoryRetention is how long unit position history entries are
	// kept; zero keeps them forever. Each unit's newest entry is always kept.
	PositionHistoryRetention time.Duration `env:"POSITION_HISTORY_RETENTION" envDefault:"0"`

	// OIDC enables SSO login when set (see OIDCEnabled).
	OIDC oidc.Config
	// OIDCDisplayName labels the SSO button on the login page.
	OIDCDisplayName string `env:"OIDC_DISPLAY_NAME" envDefault:"SSO"`

	// Discovery announces this server on the message broker and hands
	// API tokens to the other services.
	Discovery Discovery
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
	o.IssuerURL = strings.TrimSpace(o.IssuerURL)
	o.ClientID = strings.TrimSpace(o.ClientID)
	o.RedirectURL = strings.TrimSpace(o.RedirectURL)
	o.AdminGroup = strings.TrimSpace(o.AdminGroup)
	o.GroupsClaim = strings.TrimSpace(o.GroupsClaim)
	o.AccessTokenAudience = strings.TrimSpace(o.AccessTokenAudience)
	o.AccessTokenIssuers = trimList(o.AccessTokenIssuers)
	// Scopes have always been accepted separated by commas or spaces.
	o.ExtraScopes = strings.Fields(strings.ReplaceAll(strings.Join(o.ExtraScopes, " "), ",", " "))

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
		return fmt.Errorf("ADDR %q must be host:port, e.g. :8080: %w", c.Addr, err)
	}

	if len(c.JWTSecret) > 0 && len(c.JWTSecret) < accounts.MinJWTSecretLength {
		return fmt.Errorf("JWT_SECRET must be at least %d bytes long", accounts.MinJWTSecretLength)
	}

	// bcrypt can't hash longer passwords. The bootstrap admin skips the
	// password policy, so this is the only place to catch it.
	if len(c.AdminPassword) > accounts.MaxPasswordBytes {
		return fmt.Errorf("ADMIN_PASSWORD must be at most %d bytes long", accounts.MaxPasswordBytes)
	}

	if c.SessionTTL <= 0 {
		return fmt.Errorf("SESSION_TTL %s must be positive", c.SessionTTL)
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

	if err := validateOIDC(c.OIDC); err != nil {
		return err
	}

	return c.Discovery.validate()
}

// validateOIDC checks that SSO is either fully configured or off, and that
// access tokens have an issuer and an audience to check.
func validateOIDC(o oidc.Config) error {
	sso, err := validateSSO(o)
	if err != nil {
		return err
	}

	// tmd-kit oidcauth checks one audience; a list used to mean any of them.
	if strings.ContainsAny(o.AccessTokenAudience, ", ") {
		return errors.New("OIDC_ACCESS_TOKEN_AUDIENCE takes a single audience")
	}

	if o.AccessTokenAudience == "" && len(o.AccessTokenIssuers) > 0 {
		return errors.New("OIDC_ACCESS_TOKEN_ISSUERS requires OIDC_ACCESS_TOKEN_AUDIENCE to be set")
	}

	if o.AccessTokenAudience != "" && !sso && len(o.AccessTokenIssuers) == 0 {
		return errors.New("OIDC_ACCESS_TOKEN_AUDIENCE requires an issuer to trust: configure SSO (OIDC_ISSUER_URL, ...) or set OIDC_ACCESS_TOKEN_ISSUERS")
	}

	return nil
}

// validateSSO reports whether SSO sign-in is configured, which takes all
// four of its settings or none.
func validateSSO(o oidc.Config) (bool, error) {
	set := 0

	for _, v := range []string{o.IssuerURL, o.ClientID, o.ClientSecret, o.RedirectURL} {
		if v != "" {
			set++
		}
	}

	if set == 0 {
		return false, nil
	}

	if set != 4 {
		return false, errors.New("OIDC_ISSUER_URL, OIDC_CLIENT_ID, OIDC_CLIENT_SECRET and OIDC_REDIRECT_URL must all be set to enable SSO")
	}

	// A redirect URL pointing anywhere else lands the provider's response on
	// the single-page app, and sign-in silently never completes.
	u, err := url.Parse(o.RedirectURL)
	if err != nil || !u.IsAbs() || u.Path != oidc.CallbackPath {
		return false, fmt.Errorf("OIDC_REDIRECT_URL must be <public URL>%s, got %q", oidc.CallbackPath, o.RedirectURL)
	}

	return true, nil
}

// OIDCEnabled reports whether SSO login is configured.
func (c *Config) OIDCEnabled() bool { return c.OIDC.IssuerURL != "" }

// OIDCAccessTokensEnabled reports whether OIDC access tokens are accepted
// directly as API bearer tokens.
func (c *Config) OIDCAccessTokensEnabled() bool { return c.OIDC.AccessTokenAudience != "" }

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

// Prefixes is a comma-separated list of IP addresses and CIDR ranges; a bare
// address is a single-host prefix, since a list of trusted proxies is often
// just their addresses.
type Prefixes []netip.Prefix

// UnmarshalText implements encoding.TextUnmarshaler.
func (p *Prefixes) UnmarshalText(text []byte) error {
	var prefixes Prefixes

	for _, item := range trimList(strings.Split(string(text), ",")) {
		if !strings.Contains(item, "/") {
			addr, err := netip.ParseAddr(item)
			if err != nil {
				return err
			}

			addr = addr.Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))

			continue
		}

		prefix, err := netip.ParsePrefix(item)
		if err != nil {
			return err
		}

		prefixes = append(prefixes, prefix.Masked())
	}

	*p = prefixes

	return nil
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
