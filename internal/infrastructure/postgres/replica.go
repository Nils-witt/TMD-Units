package postgres

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"nilswitt.dev/tmd-kit/replica"
	"nilswitt.dev/tmd-kit/tokens"

	"nilswitt.dev/tmd-units/internal/usecase/audit"
)

// The replicated tables whose changes this server tells its clients about.
const (
	TableUnits          = "units"
	TableUnitGroups     = "unit_groups"
	TableStatusRequests = "unit_status_requests"
	TableNotifications  = "unit_notifications"
	TableGroups         = "groups"
	TableSettings       = "settings"
	TableLogouts        = "provider_logouts"
)

// ReplicaTables says for every table whether the read-only caches get it.
// Setup refuses a table that is in neither list, so a new one has to be put
// in one of them: a table with secrets, or with a state of this instance,
// into Local.
func ReplicaTables() replica.Tables {
	out := replica.Tables{
		// The audit entries about credentials stay with them.
		Replicated: []replica.Table{{
			Name: "audit_logs", OmitColumn: "target_type",
			OmitValues: []string{audit.TargetToken, audit.TargetAPIKey, audit.TargetTrackingKey},
		}},
		Local: []string{
			"api_keys", "tracking_keys", "api_tokens", "mcp_tokens", "mcp_token_scopes",
			"goose_db_version", tokens.VersionTable,
		},
	}

	for _, name := range []string{
		"users", "user_groups", "sync_remotes", "unit_positions",
		TableUnits, TableUnitGroups, TableStatusRequests, TableNotifications, TableGroups, TableSettings, TableLogouts,
	} {
		out.Replicated = append(out.Replicated, replica.Table{Name: name})
	}

	return out
}

// SchemaVersion returns the newest applied migration: instances exchange
// data only at the same one.
func SchemaVersion(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	provider, err := newMigrationProvider(db)
	if err != nil {
		return "", err
	}

	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return "", fmt.Errorf("read the migration version: %w", err)
	}

	return strconv.FormatInt(version, 10), nil
}
