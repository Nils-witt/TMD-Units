package main

import (
	"context"
	"log/slog"

	"nilswitt.dev/tmd-kit/userbus"
)

// userEventsQueue is tmd-units' queue on the tmd.users exchange, shared by
// its instances, so the broker keeps the events of a disabled user while
// every instance is down.
const userEventsQueue = "tmd.users.units"

// startUserEvents revokes the API tokens of the users the API's directory
// sync disables, until ctx is done. Without an AMQP URL it does nothing:
// such a user's tokens keep working until they expire or are revoked here.
func startUserEvents(ctx context.Context, amqpURL string, owners userbus.OwnerRevoker, host string) {
	if amqpURL == "" {
		slog.Warn("AMQP_URL is unset; the API tokens of users disabled in the directory are not revoked")
		return
	}

	bus := userbus.New(userbus.Options{
		URL: amqpURL, Queue: userEventsQueue, Origin: logoutOrigin, Name: "tmd-units users " + host,
	})

	go bus.Run(ctx, userbus.RevokeTokens(owners, slog.Default()))
}
