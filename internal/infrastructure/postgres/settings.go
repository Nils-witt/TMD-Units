package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-units/internal/domain"
)

// Keys of the settings table.
const keyMapStyleURL = "map_style_url"

// SettingsStore keeps the instance settings in the settings table, one row
// per key.
type SettingsStore struct {
	db *pgxpool.Pool
}

// NewSettingsStore returns a SettingsStore on db.
func NewSettingsStore(db *pgxpool.Pool) *SettingsStore {
	return &SettingsStore{db: db}
}

// Load returns the stored settings. Unknown keys are ignored, so a newer
// release's settings don't break an older one.
func (s *SettingsStore) Load(ctx context.Context) (domain.Settings, error) {
	var settings domain.Settings

	rows, err := All[domain.Setting](ctx, s.db, `SELECT key, value, updated_at FROM settings`)
	if err != nil {
		return settings, err
	}

	for _, row := range rows {
		if row.Key == keyMapStyleURL {
			settings.MapStyleURL = row.Value
		}
	}

	return settings, nil
}

// Save stores in.
func (s *SettingsStore) Save(ctx context.Context, in domain.Settings) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO settings (key, value, updated_at) VALUES ($1, $2, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`,
		keyMapStyleURL, in.MapStyleURL)

	return err
}
