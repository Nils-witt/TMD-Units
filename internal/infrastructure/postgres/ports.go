package postgres

import (
	"nilswitt.dev/tmd-units/internal/usecase/audit"
	"nilswitt.dev/tmd-units/internal/usecase/settings"
	"nilswitt.dev/tmd-units/internal/usecase/tracking"
	"nilswitt.dev/tmd-units/internal/usecase/units"
)

// The stores implement the ports of the use cases that run on them.
var (
	_ units.Store    = (*UnitStore)(nil)
	_ settings.Store = (*SettingsStore)(nil)
	_ audit.Store    = (*AuditStore)(nil)
	_ tracking.Store = (*TrackingKeyStore)(nil)
)
