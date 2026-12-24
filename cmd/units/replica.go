package main

import (
	"context"
	"log/slog"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-kit/instance"
	"nilswitt.dev/tmd-kit/logout"
	"nilswitt.dev/tmd-kit/replica"

	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-units/internal/usecase/settings"
	"nilswitt.dev/tmd-units/internal/usecase/units"
)

// follower brings what a read-only cache keeps in memory, and its clients, up
// to date with the changes that arrive in its database. Its fields are set
// before the node runs.
type follower struct {
	units    *units.Replicated
	settings *settings.Service
	logouts  *logout.Service
}

// openNode prepares the migrated database for this server's instance role.
func openNode(ctx context.Context, db *pgxpool.Pool, cfg instance.Config, f *follower) (*instance.Node, error) {
	schema, err := postgres.SchemaVersion(ctx, db)
	if err != nil {
		return nil, err
	}

	return instance.Open(ctx, db, cfg, instance.Options{ //nolint:wrapcheck // says what failed
		Service: discoveryServiceName, Schema: schema, Tables: postgres.ReplicaTables(), OnCommitted: f.committed,
		URL: func(in *replica.Instance) string { return in.UnitsURL },
	})
}

// committed runs after changes of tables arrived. What fails here is made up
// for by the next change of the same table.
func (f *follower) committed(ctx context.Context, tables []string) {
	for _, step := range []struct {
		run    func(ctx context.Context) error
		tables []string
	}{
		{f.logouts.Load, []string{postgres.TableLogouts}},
		{f.settings.Reload, []string{postgres.TableSettings}},
		{f.units.PublishUnits, []string{postgres.TableUnits, postgres.TableUnitGroups, postgres.TableStatusRequests, postgres.TableGroups}},
		{f.units.PublishNotifications, []string{postgres.TableNotifications}},
	} {
		if !slices.ContainsFunc(step.tables, func(t string) bool { return slices.Contains(tables, t) }) {
			continue
		}

		if err := step.run(ctx); err != nil && ctx.Err() == nil {
			slog.Error("applying replicated changes", "tables", step.tables, "err", err)
		}
	}
}
