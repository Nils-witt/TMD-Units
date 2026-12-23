package main

import (
	"context"
	"os"
	"sync"

	"nilswitt.dev/tmd-kit/instance"
	"nilswitt.dev/tmd-kit/logout"

	"nilswitt.dev/tmd-units/internal/config"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
	"nilswitt.dev/tmd-units/internal/infrastructure/remotesync"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
	"nilswitt.dev/tmd-units/internal/usecase/settings"
	"nilswitt.dev/tmd-units/internal/usecase/units"
)

// background is the work that goes on besides serving requests.
type background struct {
	cfg      *config.Config
	node     *instance.Node
	arrived  *follower
	auth     *accounts.Service
	audit    *audit.Service
	units    *units.Service
	settings *settings.Service
	sync     *remotesync.Manager
	logouts  *logout.Service

	running sync.WaitGroup
}

// start starts the work until ctx is done. A read-only cache only follows the
// cloud: cleaning up, syncing units from other servers and revoking tokens are
// the cloud's, and what they change arrives from there.
func (b *background) start(ctx context.Context) error {
	if b.cfg.Instance.ReadOnly() {
		replicated, err := units.NewReplicated(ctx, b.units)
		if err != nil {
			return err //nolint:wrapcheck // says what failed
		}

		b.arrived.units, b.arrived.settings, b.arrived.logouts = replicated, b.settings, b.logouts
	} else {
		startCleanups(ctx, b.cfg, b.audit, b.units)

		host, _ := os.Hostname()
		startUserEvents(ctx, b.cfg.Discovery.AMQPURL, b.auth, host)
		b.running.Go(func() { b.sync.Run(ctx) })
	}

	b.running.Go(func() { b.node.Run(ctx) })

	return nil
}

// wait returns when the work that writes to the database has stopped.
func (b *background) wait() { b.running.Wait() }
