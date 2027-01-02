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
	"nilswitt.dev/tmd-kit/proxyauth"
)

// loadWith loads the configuration from a minimal valid environment plus
// vars, where an empty value removes the variable.
func loadWith(vars map[string]string) (*Config, error) {
	environ := map[string]string{envDatabaseURL: testDSN, envOIDCIssuer: testIssuer, envOIDCClientID: "units-ui"}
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

	if cfg.Addr != ":8080" || cfg.DatabaseURL != testDSN || cfg.KeysDir != "./data/keys" ||
		cfg.OIDC.GroupsClaim != "groups" || cfg.OIDC.AdminGroup != "" || cfg.OIDC.DiscoveryTimeout != 15*time.Second ||
		cfg.Logout.Retention != 48*time.Hour || cfg.Logout.Queue != "oidc.logout.units" ||
		cfg.AuditLogRetention != 0 || cfg.PositionHistoryRetention != 0 || len(cfg.Renamed) != 0 {
		t.Errorf("defaults = %+v", cfg)
	}

	if want := []string{"openid", "profile", "email", "offline_access"}; !slices.Equal(cfg.OIDC.Scopes, want) {
		t.Errorf("scopes = %q, want %q", cfg.OIDC.Scopes, want)
	}

	if cfg.Log != (logging.Config{Level: slog.LevelInfo, Format: logging.FormatJSON}) {
		t.Errorf("log = %+v", cfg.Log)
	}

	if cfg.Discovery.Enabled() {
		t.Error("an optional feature is on by default")
	}
}

func TestLoadRejects(t *testing.T) {
	t.Parallel()

	tests := map[string]map[string]string{
		"no database URL":        {envDatabaseURL: ""},
		"bare port":              {"HTTP_ADDR": "8080"},
		"negative retention":     {"AUDIT_LOG_RETENTION": "-1h"},
		"bad trusted proxy":      {"TRUSTED_PROXIES": "10.0.0.0/8, proxy"},
		"bad log level":          {"LOG_LEVEL": "loud"},
		"bad log format":         {"LOG_FORMAT": "xml"},
		"no issuer":              {envOIDCIssuer: ""},
		"no client ID":           {envOIDCClientID: ""},
		"scopes without openid":  {"OIDC_SCOPES": "profile email"},
		"zero discovery timeout": {"OIDC_DISCOVERY_TIMEOUT": "0s"},
		"zero logout retention":  {"OIDC_LOGOUT_RETENTION": "0s"},
		"short logout retention": {"OIDC_LOGOUT_RETENTION": "24h"},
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
	if !slices.Equal(cfg.ProxyAuth.TrustedProxies, want) {
		t.Errorf("proxies = %v, want %v", cfg.ProxyAuth.TrustedProxies, want)
	}
}

func TestLoadProxyAuth(t *testing.T) {
	t.Parallel()

	const header, trusted = "PROXY_AUTH_HEADER", "TRUSTED_PROXIES"

	cfg, err := loadWith(map[string]string{header: " X-SSL-Client-CN ", trusted: "10.0.0.1", "PROXY_AUTH_MATCH": "Email"})
	if err != nil {
		t.Fatal(err)
	}

	if cfg.ProxyAuth.Header != "X-SSL-Client-CN" || cfg.ProxyAuth.Match != proxyauth.MatchEmail {
		t.Errorf("proxy auth = %+v", cfg.ProxyAuth)
	}

	if cfg, err = loadWith(nil); err != nil || cfg.ProxyAuth.Enabled() {
		t.Errorf("certificates are on by default (%v)", err)
	}

	if _, err := loadWith(map[string]string{header: "X-SSL-Client-CN"}); err == nil {
		t.Error("accepted the header without trusted proxies")
	}

	if _, err := loadWith(map[string]string{"PROXY_AUTH_MATCH": "dn"}); err == nil {
		t.Error("accepted an unknown match")
	}
}

func TestLoadScopes(t *testing.T) {
	t.Parallel()

	cfg, err := loadWith(map[string]string{"OIDC_SCOPES": " openid  groups offline_access "})
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"openid", "groups", "offline_access"}; !slices.Equal(cfg.OIDC.Scopes, want) {
		t.Errorf("scopes = %q, want %q", cfg.OIDC.Scopes, want)
	}
}

func TestLoadIssuers(t *testing.T) {
	t.Parallel()

	cfg, err := loadWith(map[string]string{
		"OIDC_TRUSTED_ISSUERS":  "https://other.example",
		"OIDC_READONLY_ISSUERS": "https://ro.example",
		"OIDC_AUDIENCE":         " units ",
	})
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{testIssuer, "https://other.example", "https://ro.example"}; !slices.Equal(cfg.OIDC.Issuers(), want) {
		t.Errorf("issuers = %q, want %q", cfg.OIDC.Issuers(), want)
	}

	if got := cfg.OIDC.Options().Audience; got != "units" {
		t.Errorf("audience = %q, want units", got)
	}
}

// Variables of earlier versions are reported, not read.
func TestLoadRenamed(t *testing.T) {
	t.Parallel()

	cfg, err := loadWith(map[string]string{"ADDR": ":9000", "ADMIN_PASSWORD": "secret", "OIDC_ISSUER_URL": testIssuer})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"ADDR (now HTTP_ADDR)", "ADMIN_PASSWORD ", "OIDC_ISSUER_URL "}
	if len(cfg.Renamed) != len(want) || cfg.Addr != ":8080" {
		t.Fatalf("renamed = %q, addr %q", cfg.Renamed, cfg.Addr)
	}

	for i, prefix := range want {
		if !strings.HasPrefix(cfg.Renamed[i], prefix) {
			t.Errorf("renamed[%d] = %q, want prefix %q", i, cfg.Renamed[i], prefix)
		}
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

	cfg, err := load(map[string]string{
		envDatabaseURL: testDSN, envOIDCIssuer: testIssuer, envOIDCClientID: "units-ui",
		"HTTP_ADDR": "", "OIDC_SCOPES": "", "SERVICE_TOKEN_CLIENTS": "", "OIDC_GROUPS_CLAIM": "", "AUDIT_LOG_RETENTION": "",
	})
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Addr != ":8080" || len(cfg.OIDC.Scopes) != 4 || !slices.Equal(cfg.Discovery.Clients, []string{clientAPI}) || cfg.OIDC.GroupsClaim != "groups" {
		t.Errorf("empty values did not fall back to the defaults: %+v", cfg)
	}
}
