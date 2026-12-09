package config

import (
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-kit/logging"
)

func TestLoadOIDCAccessTokens(t *testing.T) {
	sso := map[string]string{
		"OIDC_ISSUER_URL":    "https://idp.example",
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
		{"audience with extra issuer", map[string]string{envAccessTokenAudience: clientAPI, "OIDC_ACCESS_TOKEN_ISSUERS": "https://idp.example"}, false, false, clientAPI}, //nolint:gosec // G101: variable names, not credentials
		{"several audiences", map[string]string{envAccessTokenAudience: "api,client"}, true, true, ""},
		{"audience without issuer", map[string]string{envAccessTokenAudience: clientAPI}, false, true, ""},
		{"issuer without audience", map[string]string{"OIDC_ACCESS_TOKEN_ISSUERS": "https://idp.example"}, true, true, ""}, //nolint:gosec // G101: variable names, not credentials
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []string{"OIDC_ISSUER_URL", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET", "OIDC_REDIRECT_URL", envAccessTokenAudience, "OIDC_ACCESS_TOKEN_ISSUERS"} {
				t.Setenv(k, "")
			}

			if tc.sso {
				for k, v := range sso {
					t.Setenv(k, v)
				}
			}

			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			cfg, err := Load()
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
	t.Setenv("ADMIN_PASSWORD", strings.Repeat("x", 72))

	if _, err := Load(); err != nil {
		t.Fatalf("72 bytes: err = %v, want nil", err)
	}

	t.Setenv("ADMIN_PASSWORD", strings.Repeat("x", 73))

	if _, err := Load(); err == nil {
		t.Fatal("73 bytes: err = nil, want error")
	}
}

func TestLoadPositionHistoryRetention(t *testing.T) {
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
			t.Setenv("POSITION_HISTORY_RETENTION", tc.value)

			cfg, err := Load()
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
			t.Setenv("CORS_ALLOWED_ORIGINS", tc.raw)

			cfg, err := Load()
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
	tests := []struct {
		name, level, format string
		want                logging.Config
		wantErr             bool
	}{
		{"defaults", "", "", logging.Config{Level: slog.LevelInfo, Format: logging.FormatJSON}, false},
		{"debug text", "debug", "text", logging.Config{Level: slog.LevelDebug, Format: logging.FormatText}, false},
		{"bad level", "loud", "", logging.Config{}, true},
		{"bad format", "", "xml", logging.Config{}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LOG_LEVEL", tc.level)
			t.Setenv("LOG_FORMAT", tc.format)

			cfg, err := Load()
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %t", err, tc.wantErr)
			}

			if err == nil && cfg.Log != tc.want {
				t.Errorf("log = %+v, want %+v", cfg.Log, tc.want)
			}
		})
	}
}
