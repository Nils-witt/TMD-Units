package config

import (
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-kit/logging"
)

// loadWith loads the configuration from a minimal valid environment plus
// vars, where an empty value removes the variable.
func loadWith(vars map[string]string) (*Config, error) {
	environ := map[string]string{envDatabaseURL: testDSN}
	maps.Copy(environ, vars)
	maps.DeleteFunc(environ, func(_, v string) bool { return v == "" })

	return load(environ)
}

func TestLoadDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := loadWith(nil)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Addr != ":8080" || cfg.DatabaseURL != testDSN || cfg.SessionTTL != 24*time.Hour || cfg.KeysDir != "./data/keys" ||
		cfg.AdminUsername != "admin" || cfg.OIDCDisplayName != "SSO" || cfg.OIDC.GroupsClaim != "groups" ||
		cfg.CookieSecure || cfg.AuditLogRetention != 0 || cfg.PositionHistoryRetention != 0 {
		t.Errorf("defaults = %+v", cfg)
	}

	if cfg.Log != (logging.Config{Level: slog.LevelInfo, Format: logging.FormatJSON}) {
		t.Errorf("log = %+v", cfg.Log)
	}

	if cfg.OIDCEnabled() || cfg.OIDCAccessTokensEnabled() || cfg.Discovery.Enabled() {
		t.Error("an optional feature is on by default")
	}
}

func TestLoadRejects(t *testing.T) {
	t.Parallel()

	tests := map[string]map[string]string{
		"no database URL":     {envDatabaseURL: ""},
		"bare port":           {"ADDR": "8080"},
		"short JWT secret":    {"JWT_SECRET": "short"},
		"bad boolean":         {"COOKIE_SECURE": "yes"},
		"bad session TTL":     {"SESSION_TTL": "a day"},
		"zero session TTL":    {"SESSION_TTL": "0s"},
		"negative retention":  {"AUDIT_LOG_RETENTION": "-1h"},
		"bad trusted proxy":   {"TRUSTED_PROXIES": "10.0.0.0/8, proxy"},
		"bad log level":       {"LOG_LEVEL": "loud"},
		"bad log format":      {"LOG_FORMAT": "xml"},
		"partial SSO":         {"OIDC_ISSUER_URL": testIssuer},
		"wrong redirect path": {"OIDC_ISSUER_URL": testIssuer, "OIDC_CLIENT_ID": "c", "OIDC_CLIENT_SECRET": "s", "OIDC_REDIRECT_URL": "https://app.example/callback"},
	}
	for name, vars := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, err := loadWith(vars); err == nil {
				t.Error("accepted")
			}
		})
	}
}

func TestLoadTrustedProxies(t *testing.T) {
	t.Parallel()

	cfg, err := loadWith(map[string]string{"TRUSTED_PROXIES": " 10.0.0.0/8 , 192.168.1.7, ::ffff:172.16.0.1,"})
	if err != nil {
		t.Fatal(err)
	}

	want := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.168.1.7/32"), netip.MustParsePrefix("172.16.0.1/32")}
	if !slices.Equal(cfg.TrustedProxies, want) {
		t.Errorf("proxies = %v, want %v", cfg.TrustedProxies, want)
	}
}

func TestLoadExtraScopes(t *testing.T) {
	t.Parallel()

	cfg, err := loadWith(map[string]string{"OIDC_EXTRA_SCOPES": "groups,offline_access  roles"})
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"groups", "offline_access", "roles"}; !slices.Equal(cfg.OIDC.ExtraScopes, want) {
		t.Errorf("scopes = %q, want %q", cfg.OIDC.ExtraScopes, want)
	}
}

func TestLoadOIDCAccessTokens(t *testing.T) {
	t.Parallel()

	sso := map[string]string{
		"OIDC_ISSUER_URL":    testIssuer,
		"OIDC_CLIENT_ID":     "client",
		"OIDC_CLIENT_SECRET": "secret",
		"OIDC_REDIRECT_URL":  "https://app.example/api/auth/oidc/callback",
	}

	tests := []struct {
		name         string
		env          map[string]string
		sso          bool
		wantErr      bool
		wantAudience string
	}{
		{"disabled", nil, false, false, ""},
		{"audience with sso", map[string]string{envAccessTokenAudience: " api "}, true, false, clientAPI},
		{"audience with extra issuer", map[string]string{envAccessTokenAudience: clientAPI, "OIDC_ACCESS_TOKEN_ISSUERS": testIssuer}, false, false, clientAPI},
		{"several audiences", map[string]string{envAccessTokenAudience: "api,client"}, true, true, ""},
		{"audience without issuer", map[string]string{envAccessTokenAudience: clientAPI}, false, true, ""},
		{"issuer without audience", map[string]string{"OIDC_ACCESS_TOKEN_ISSUERS": testIssuer}, true, true, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			vars := maps.Clone(tc.env)
			if vars == nil {
				vars = map[string]string{}
			}

			if tc.sso {
				maps.Copy(vars, sso)
			}

			cfg, err := loadWith(vars)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %t", err, tc.wantErr)
			}

			if err == nil && cfg.OIDC.AccessTokenAudience != tc.wantAudience {
				t.Errorf("audience = %q, want %q", cfg.OIDC.AccessTokenAudience, tc.wantAudience)
			}
		})
	}
}

func TestLoadAdminPasswordLength(t *testing.T) {
	t.Parallel()

	if _, err := loadWith(map[string]string{"ADMIN_PASSWORD": strings.Repeat("x", 72)}); err != nil {
		t.Fatalf("72 bytes: err = %v, want nil", err)
	}

	if _, err := loadWith(map[string]string{"ADMIN_PASSWORD": strings.Repeat("x", 73)}); err == nil {
		t.Fatal("73 bytes: err = nil, want error")
	}
}

func TestLoadPositionHistoryRetention(t *testing.T) {
	t.Parallel()

	tests := []struct {
		value   string
		want    time.Duration
		wantErr bool
	}{
		{"", 0, false},
		{"720h", 720 * time.Hour, false},
		{"-1h", 0, true},
		{"soon", 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.value, func(t *testing.T) {
			t.Parallel()

			cfg, err := loadWith(map[string]string{"POSITION_HISTORY_RETENTION": tc.value})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %t", err, tc.wantErr)
			}

			if err == nil && cfg.PositionHistoryRetention != tc.want {
				t.Errorf("retention = %s, want %s", cfg.PositionHistoryRetention, tc.want)
			}
		})
	}
}

func TestLoadCORSAllowedOrigins(t *testing.T) {
	t.Parallel()

	tests := []struct {
		raw     string
		want    []string
		wantErr bool
	}{
		{"", nil, false},
		{"https://Maps.Example.com, http://localhost:5173/", []string{"https://maps.example.com", "http://localhost:5173"}, false},
		{"https://[::1]:5173", []string{"https://[::1]:5173"}, false},
		{"*", nil, true},
		{"https://*.example.com", nil, true},
		{"maps.example.com", nil, true},
		{"ftp://maps.example.com", nil, true},
		{"https://maps.example.com/app", nil, true},
		{"https://maps.example.com?x=1", nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()

			cfg, err := loadWith(map[string]string{"CORS_ALLOWED_ORIGINS": tc.raw})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %t", err, tc.wantErr)
			}

			if err == nil && !slices.Equal(cfg.CORSAllowedOrigins, tc.want) {
				t.Errorf("origins = %q, want %q", cfg.CORSAllowedOrigins, tc.want)
			}
		})
	}
}

func TestLoadLogging(t *testing.T) {
	t.Parallel()

	cfg, err := loadWith(map[string]string{"LOG_LEVEL": "debug", "LOG_FORMAT": "text"})
	if err != nil {
		t.Fatal(err)
	}

	if want := (logging.Config{Level: slog.LevelDebug, Format: logging.FormatText}); cfg.Log != want {
		t.Errorf("log = %+v, want %+v", cfg.Log, want)
	}
}

// An empty variable counts as unset, as before caarlos0/env: compose files
// pass ${VAR:-} for every optional one.
func TestLoadEmptyMeansDefault(t *testing.T) {
	t.Parallel()

	cfg, err := load(map[string]string{envDatabaseURL: testDSN, "ADDR": "", "SESSION_TTL": "", "SERVICE_TOKEN_CLIENTS": "", "OIDC_GROUPS_CLAIM": "", "AUDIT_LOG_RETENTION": "", "COOKIE_SECURE": ""})
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Addr != ":8080" || cfg.SessionTTL != 24*time.Hour || !slices.Equal(cfg.Discovery.Clients, []string{clientAPI}) || cfg.OIDC.GroupsClaim != "groups" {
		t.Errorf("empty values did not fall back to the defaults: %+v", cfg)
	}
}
