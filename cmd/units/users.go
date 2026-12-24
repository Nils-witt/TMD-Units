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

// userAccounts are what the events of disabled users change.
type userAccounts interface {
	userbus.OwnerRevoker
	userbus.UserDisabler
}

// startUserEvents revokes the API tokens of the users the API's directory
// sync disables, and shuts out their client certificates, until ctx is done.
// Without an AMQP URL it does nothing: such a user's tokens keep working until
// they expire or are revoked here, and their certificates until the account is
// deleted.
func startUserEvents(ctx context.Context, amqpURL string, users userAccounts, host string) {
	if amqpURL == "" {
		slog.Warn("AMQP_URL is unset; the API tokens and client certificates of users disabled in the directory keep working")
		return
	}

	bus := userbus.New(userbus.Options{
		URL: amqpURL, Queue: userEventsQueue, Origin: logoutOrigin, Name: "tmd-units users " + host,
	})

	go bus.Run(ctx, userbus.DisableUsers(users, userbus.RevokeTokens(users, slog.Default())))
}
