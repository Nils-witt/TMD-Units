package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/servicebus"
	kittokens "nilswitt.dev/tmd-kit/tokens"
	"nilswitt.dev/tmd-units/internal/config"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
)

// discoveryServiceName is what this server announces itself as.
const discoveryServiceName = "units"

// errClientNotAllowed refuses a token request from a service not listed in
// SERVICE_TOKEN_CLIENTS.
var errClientNotAllowed = errors.New("this service may not get a token here")

// serviceTokenStore issues service tokens; *accounts.Service implements it.
type serviceTokenStore interface {
	ReplaceServiceToken(ctx context.Context, client, instance string, ttl time.Duration) (string, time.Time, error)
}

// auditRecorder records issued tokens; *audit.Service implements it.
type auditRecorder interface {
	Record(ctx context.Context, e audit.Entry)
}

// startDiscovery announces this server on the broker and answers the token
// requests of the allowed services, until ctx is done. It does nothing
// without SERVICE_DISCOVERY_SECRET or AMQP_URL.
func startDiscovery(ctx context.Context, cfg config.Discovery, tokens serviceTokenStore, auditLog auditRecorder, instanceName string) error {
	if cfg.Secret == "" {
		return nil
	}

	if cfg.AMQPURL == "" {
		slog.Warn("SERVICE_DISCOVERY_SECRET is set but AMQP_URL is not; service discovery is off")
		return nil
	}

	host, _ := os.Hostname()

	name := "units " + host
	if instanceName != "" {
		name = instanceName + " (" + host + ")"
	}

	bus, err := servicebus.New(servicebus.Options{
		URL:    cfg.AMQPURL,
		Secret: []byte(cfg.Secret),
		Name:   "units discovery " + host,
		Self: servicebus.Announcement{
			Service: discoveryServiceName, InstanceID: host, Name: name,
			URL: cfg.URL, Version: buildinfo.Get().Version,
		},
		AnnounceInterval: cfg.AnnounceInterval,
	})
	if err != nil {
		return fmt.Errorf("service discovery: %w", err)
	}

	bus.ServeTokens(tokenIssuer(tokens, auditLog, cfg.Clients, cfg.TokenTTL))
	go bus.Run(ctx)

	slog.Info("service discovery on", "service_url", cfg.URL, "token_clients", strings.Join(cfg.Clients, ","))

	return nil
}

// tokenIssuer issues a token valid for ttl to the services in clients.
func tokenIssuer(tokens serviceTokenStore, auditLog auditRecorder, clients []string, ttl time.Duration) servicebus.IssueFunc {
	return func(ctx context.Context, req servicebus.TokenRequest) (string, time.Time, error) {
		if !slices.Contains(clients, req.Client) {
			return "", time.Time{}, fmt.Errorf("%w: %q", errClientNotAllowed, req.Client)
		}

		token, expiresAt, err := tokens.ReplaceServiceToken(ctx, req.Client, req.ClientInstance, ttl)
		if err != nil {
			slog.Error("service discovery: issuing a token failed", "client", req.Client, "err", err)
			return "", time.Time{}, errors.New("issuing the token failed")
		}

		hint := kittokens.Hint(token)
		slog.Info("service discovery: issued a token", "client", req.Client, "instance", req.ClientInstance, "hint", hint)
		auditLog.Record(ctx, audit.Entry{
			Action: audit.ActionTokenCreate, ActorName: "service discovery",
			TargetType: audit.TargetToken, TargetName: "auto:" + req.ClientInstance,
			Details: map[string]any{"user": "service:" + req.Client, "hint": hint},
		})

		return token, expiresAt, nil
	}
}
