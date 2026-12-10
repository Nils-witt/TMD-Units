package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"nilswitt.dev/tmd-kit/servicebus"
)

// Discovery lets this server announce itself on the message broker
// (AMQPURL) and hand API tokens to the services in Clients, so they find it
// without a hand-made token. An empty Secret turns it off.
type Discovery struct {
	// AMQPURL is amqp://user:pass@host:5672/vhost or amqps://… for TLS.
	AMQPURL string `env:"AMQP_URL"`
	// Secret is shared by every service; messages not signed with it are
	// ignored.
	Secret string `env:"SERVICE_DISCOVERY_SECRET"`
	// URL is where the other services reach this server, e.g.
	// http://units:8080.
	URL string `env:"SERVICE_URL"`
	// TokenTTL is how long an issued token lasts; the services renew it at
	// half its lifetime.
	TokenTTL time.Duration `env:"SERVICE_TOKEN_TTL" envDefault:"168h"`
	// Clients are the services that may get a token.
	Clients          []string      `env:"SERVICE_TOKEN_CLIENTS"     envDefault:"api" envSeparator:","`
	AnnounceInterval time.Duration `env:"SERVICE_ANNOUNCE_INTERVAL" envDefault:"1m"`
}

// Enabled reports whether this server takes part in service discovery.
func (d Discovery) Enabled() bool { return d.Secret != "" && d.AMQPURL != "" }

func (d Discovery) validate() error {
	if d.AMQPURL != "" && !strings.HasPrefix(d.AMQPURL, "amqp://") && !strings.HasPrefix(d.AMQPURL, "amqps://") {
		return errors.New("AMQP_URL must start with amqp:// or amqps://")
	}

	if d.TokenTTL < time.Hour {
		return fmt.Errorf("SERVICE_TOKEN_TTL %s must be at least 1h, such as 168h", d.TokenTTL)
	}

	if d.AnnounceInterval < time.Second {
		return fmt.Errorf("SERVICE_ANNOUNCE_INTERVAL %s must be at least 1s, such as 1m", d.AnnounceInterval)
	}

	if d.Secret == "" {
		return nil
	}

	if len(d.Secret) < servicebus.MinSecretLen {
		return fmt.Errorf("SERVICE_DISCOVERY_SECRET must be at least %d bytes", servicebus.MinSecretLen)
	}

	if u, err := url.Parse(d.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("SERVICE_URL must be the http(s):// URL the other services reach this server at, e.g. http://units:8080")
	}

	return nil
}
