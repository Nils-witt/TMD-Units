// Package config reads the server configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"nilswitt.dev/tmd-kit/logging"
	"nilswitt.dev/tmd-units/internal/auth"
)

// Config is the server configuration.
type Config struct {
	// Log sets the level (LOG_LEVEL) and format (LOG_FORMAT) of the log.
	Log logging.Config

	Addr        string
	DatabaseURL string
	SessionTTL  time.Duration
	// JWTSecret signs access tokens. Empty means main generates a random
	// one, so tokens stop working when the server restarts.
	JWTSecret []byte
	// CookieSecure marks the short-lived SSO sign-in cookie as HTTPS-only.
	CookieSecure bool

	// InstanceName labels this deployment in the UI (page title, header,
	// login page). Empty means the UI shows the product name.
	InstanceName string

	// TrustedProxies are the reverse proxies whose X-Forwarded-For and
	// X-Real-IP headers are believed. Empty means the headers are ignored.
	TrustedProxies []netip.Prefix

	// CORSAllowedOrigins are the origins ("scheme://host[:port]", lower
	// case) of other web apps allowed to call the API from the browser,
	// including the unit event WebSocket. Empty means same-origin only.
	CORSAllowedOrigins []string

	// KeysDir holds this instance's server UUID and RSA key pair, which it
	// authenticates to sync remotes with (see internal/remotesync). Both are
	// generated on first startup and must persist, or every remote has to
	// register the new identity.
	KeysDir string

	// Initial admin account, created on startup if no users exist yet.
	AdminUsername string
	AdminPassword string

	// AuditLogRetention is how long audit log entries are kept; zero keeps
	// them forever.
	AuditLogRetention time.Duration
	// PositionHistoryRetention is how long unit position history entries are
	// kept; zero keeps them forever. Each unit's newest entry is always kept.
	PositionHistoryRetention time.Duration

	// OIDC enables SSO login when set (see OIDCEnabled).
	OIDC auth.OIDCConfig
	// OIDCDisplayName labels the SSO button on the login page.
	OIDCDisplayName string

	// Discovery announces this server on the message broker and hands
	// API tokens to the other services.
	Discovery Discovery
}

// Load reads the configuration from the environment and validates it.
func Load() (*Config, error) {
	ttl, err := time.ParseDuration(getEnv("SESSION_TTL", "24h"))
	if err != nil {
		return nil, fmt.Errorf("invalid SESSION_TTL: %w", err)
	}

	secure, err := strconv.ParseBool(getEnv("COOKIE_SECURE", "false"))
	if err != nil {
		return nil, fmt.Errorf("invalid COOKIE_SECURE: %w", err)
	}

	jwtSecret := []byte(os.Getenv("JWT_SECRET"))
	if len(jwtSecret) > 0 && len(jwtSecret) < auth.MinJWTSecretLength {
		return nil, fmt.Errorf("JWT_SECRET must be at least %d bytes long", auth.MinJWTSecretLength)
	}

	retention, err := parseRetention("AUDIT_LOG_RETENTION")
	if err != nil {
		return nil, err
	}

	historyRetention, err := parseRetention("POSITION_HISTORY_RETENTION")
	if err != nil {
		return nil, err
	}

	// bcrypt can't hash longer passwords. The bootstrap admin skips the
	// password policy, so this is the only place to catch it.
	adminPassword := os.Getenv("ADMIN_PASSWORD")
	if len(adminPassword) > auth.MaxPasswordBytes {
		return nil, fmt.Errorf("ADMIN_PASSWORD must be at most %d bytes long", auth.MaxPasswordBytes)
	}

	proxies, err := parsePrefixes(os.Getenv("TRUSTED_PROXIES"))
	if err != nil {
		return nil, fmt.Errorf("invalid TRUSTED_PROXIES: %w", err)
	}

	origins, err := parseOrigins(os.Getenv("CORS_ALLOWED_ORIGINS"))
	if err != nil {
		return nil, fmt.Errorf("invalid CORS_ALLOWED_ORIGINS: %w", err)
	}

	discovery, err := loadDiscovery()
	if err != nil {
		return nil, err
	}

	log, err := loadLogging()
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		Log:                      log,
		Discovery:                discovery,
		Addr:                     getEnv("ADDR", ":8080"),
		DatabaseURL:              getEnv("DATABASE_URL", "postgres://app:app@localhost:5432/app?sslmode=disable"),
		SessionTTL:               ttl,
		JWTSecret:                jwtSecret,
		CookieSecure:             secure,
		InstanceName:             strings.TrimSpace(os.Getenv("INSTANCE_NAME")),
		TrustedProxies:           proxies,
		CORSAllowedOrigins:       origins,
		AuditLogRetention:        retention,
		PositionHistoryRetention: historyRetention,
		KeysDir:                  getEnv("KEYS_DIR", "./data/keys"),
		AdminUsername:            getEnv("ADMIN_USERNAME", "admin"),
		AdminPassword:            adminPassword,
		OIDC: auth.OIDCConfig{
			IssuerURL:    os.Getenv("OIDC_ISSUER_URL"),
			ClientID:     os.Getenv("OIDC_CLIENT_ID"),
			ClientSecret: os.Getenv("OIDC_CLIENT_SECRET"),
			RedirectURL:  os.Getenv("OIDC_REDIRECT_URL"),
			ExtraScopes:  strings.Fields(strings.ReplaceAll(os.Getenv("OIDC_EXTRA_SCOPES"), ",", " ")),
			AdminGroup:   strings.TrimSpace(os.Getenv("OIDC_ADMIN_GROUP")),
			GroupsClaim:  getEnv("OIDC_GROUPS_CLAIM", "groups"),

			AccessTokenAudience: strings.TrimSpace(os.Getenv("OIDC_ACCESS_TOKEN_AUDIENCE")),
			AccessTokenIssuers:  splitList(os.Getenv("OIDC_ACCESS_TOKEN_ISSUERS")),
		},
		OIDCDisplayName: getEnv("OIDC_DISPLAY_NAME", "SSO"),
	}

	if err := validateOIDC(cfg.OIDC); err != nil {
		return nil, err
	}

	return cfg, nil
}

// validateOIDC checks that SSO is either fully configured or off, and that
// access tokens have an issuer and an audience to check.
func validateOIDC(o auth.OIDCConfig) error {
	sso, err := validateSSO(o)
	if err != nil {
		return err
	}

	// tmd-kit oidcauth checks one audience; a list used to mean any of them.
	if strings.Contains(o.AccessTokenAudience, ",") {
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
func validateSSO(o auth.OIDCConfig) (bool, error) {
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
	if err != nil || !u.IsAbs() || u.Path != auth.OIDCCallbackPath {
		return false, fmt.Errorf("OIDC_REDIRECT_URL must be <public URL>%s, got %q", auth.OIDCCallbackPath, o.RedirectURL)
	}

	return true, nil
}

// OIDCEnabled reports whether SSO login is configured.
func (c *Config) OIDCEnabled() bool { return c.OIDC.IssuerURL != "" }

// OIDCAccessTokensEnabled reports whether OIDC access tokens are accepted
// directly as API bearer tokens.
func (c *Config) OIDCAccessTokensEnabled() bool { return c.OIDC.AccessTokenAudience != "" }

// splitList splits a comma-separated list, trimming whitespace around each
// entry and skipping blank ones.
func splitList(raw string) []string {
	var values []string

	for entry := range strings.SplitSeq(raw, ",") {
		if entry = strings.TrimSpace(entry); entry != "" {
			values = append(values, entry)
		}
	}

	return values
}

// parseOrigins parses a comma-separated list of web origins such as
// https://maps.example.com, normalized to lower case without a trailing
// slash. Wildcards are rejected: the API would then answer any site.
func parseOrigins(list string) ([]string, error) {
	var origins []string

	for _, item := range splitList(list) {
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

// parsePrefixes parses a comma-separated list of IP addresses and CIDR
// ranges; a bare address becomes a single-host prefix.
func parsePrefixes(list string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix

	for item := range strings.SplitSeq(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}

		if !strings.Contains(item, "/") {
			addr, err := netip.ParseAddr(item)
			if err != nil {
				return nil, err
			}

			addr = addr.Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))

			continue
		}

		prefix, err := netip.ParsePrefix(item)
		if err != nil {
			return nil, err
		}

		prefixes = append(prefixes, prefix.Masked())
	}

	return prefixes, nil
}

// loadLogging reads LOG_LEVEL and LOG_FORMAT, which default to info and
// json as in every TMD service.
func loadLogging() (logging.Config, error) {
	c := logging.Config{Level: slog.LevelInfo, Format: logging.FormatJSON}

	if v := os.Getenv("LOG_LEVEL"); v != "" {
		if err := c.Level.UnmarshalText([]byte(v)); err != nil {
			return logging.Config{}, fmt.Errorf("invalid LOG_LEVEL: %w", err)
		}
	}

	if v := os.Getenv("LOG_FORMAT"); v != "" {
		if err := c.Format.UnmarshalText([]byte(v)); err != nil {
			return logging.Config{}, fmt.Errorf("invalid LOG_FORMAT: %w", err)
		}
	}

	return c, nil
}

// parseRetention reads the environment variable key as a non-negative
// duration, zero when unset.
func parseRetention(key string) (time.Duration, error) {
	d, err := time.ParseDuration(getEnv(key, "0"))
	if err != nil || d < 0 {
		return 0, fmt.Errorf("invalid %s: must be a non-negative duration such as 2160h", key)
	}

	return d, nil
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}

	return fallback
}
