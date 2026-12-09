package config

import (
	"slices"
	"testing"
	"time"
)

func TestLoadDiscovery(t *testing.T) {
	t.Parallel()

	secret := "0123456789abcdef0123456789abcdef"

	tests := []struct {
		name    string
		env     map[string]string
		wantErr bool
		enabled bool
	}{
		{"off", nil, false, false},
		{"on", map[string]string{envDiscoverySecret: secret, envServiceURL: "http://units:8080", "AMQP_URL": "amqp://rabbit"}, false, true},
		{"secret without broker", map[string]string{envDiscoverySecret: secret, envServiceURL: "http://units:8080"}, false, false},
		{"short secret", map[string]string{envDiscoverySecret: "short", envServiceURL: "http://units:8080"}, true, false},
		{"no URL", map[string]string{envDiscoverySecret: secret}, true, false},
		{"bad URL", map[string]string{envDiscoverySecret: secret, envServiceURL: "units:8080"}, true, false},
		{"bad broker URL", map[string]string{"AMQP_URL": "http://rabbit"}, true, false},
		{"short token TTL", map[string]string{"SERVICE_TOKEN_TTL": "30m"}, true, false},
		{"short announce interval", map[string]string{"SERVICE_ANNOUNCE_INTERVAL": "10ms"}, true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg, err := loadWith(tc.env)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %t", err, tc.wantErr)
			}

			if err != nil {
				return
			}

			d := cfg.Discovery

			if d.Enabled() != tc.enabled {
				t.Errorf("Enabled() = %t, want %t", d.Enabled(), tc.enabled)
			}

			if !slices.Equal(d.Clients, []string{clientAPI}) || d.TokenTTL != 168*time.Hour || d.AnnounceInterval != time.Minute {
				t.Errorf("defaults = %+v", d)
			}
		})
	}
}
