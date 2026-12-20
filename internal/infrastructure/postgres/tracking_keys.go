package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-units/internal/domain"
)

const trackingKeyColumns = `id, unit_id, key_hash, label, created_at, last_used_at, created_by_id`

// TrackingKeyStore keeps the tracking apps' keys.
type TrackingKeyStore struct {
	db *pgxpool.Pool
}

// NewTrackingKeyStore returns a TrackingKeyStore on db.
func NewTrackingKeyStore(db *pgxpool.Pool) *TrackingKeyStore {
	return &TrackingKeyStore{db: db}
}

// Create stores key for its local unit. A missing unit is
// domain.ErrUnitNotFound, a mirrored one domain.ErrUnitSynced.
func (s *TrackingKeyStore) Create(ctx context.Context, key *domain.TrackingKey) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// The share lock keeps sync from taking the unit over meanwhile.
		unit, err := getUnit(ctx, tx, key.UnitID, " FOR SHARE")
		if err != nil {
			return err
		}

		if unit.SyncRemoteID != nil {
			return domain.ErrUnitSynced
		}

		_, err = tx.Exec(ctx, `INSERT INTO tracking_keys (`+trackingKeyColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			key.ID, key.UnitID, key.KeyHash, key.Label, key.CreatedAt, key.LastUsedAt, key.CreatedByID)
		if err != nil {
			return fmt.Errorf("create tracking key for unit %s: %w", key.UnitID, err)
		}

		return nil
	})
}

// List returns the unit's keys with their creators, oldest first. A missing
// unit is domain.ErrUnitNotFound.
func (s *TrackingKeyStore) List(ctx context.Context, unitID uuid.UUID) ([]domain.TrackingKey, error) {
	if err := unitExists(ctx, s.db, unitID); err != nil {
		return nil, err
	}

	keys, err := All[domain.TrackingKey](ctx, s.db,
		`SELECT `+trackingKeyColumns+` FROM tracking_keys WHERE unit_id = $1 ORDER BY created_at, id`, unitID)
	if err != nil {
		return nil, fmt.Errorf("list tracking keys of unit %s: %w", unitID, err)
	}

	if err := s.loadCreators(ctx, keys); err != nil {
		return nil, err
	}

	return keys, nil
}

// Delete removes the unit's key with id and returns it, or
// domain.ErrTrackingKeyNotFound.
func (s *TrackingKeyStore) Delete(ctx context.Context, unitID, id uuid.UUID) (*domain.TrackingKey, error) {
	key, err := One[domain.TrackingKey](ctx, s.db,
		`DELETE FROM tracking_keys WHERE unit_id = $1 AND id = $2 RETURNING `+trackingKeyColumns, unitID, id)
	if errors.Is(err, ErrNotFound) {
		return nil, domain.ErrTrackingKeyNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("delete tracking key %s: %w", id, err)
	}

	return &key, nil
}

// FindByHash returns the key with this SHA-256 and its creator, or
// domain.ErrTrackingKeyNotFound.
func (s *TrackingKeyStore) FindByHash(ctx context.Context, hash []byte) (*domain.TrackingKey, error) {
	key, err := One[domain.TrackingKey](ctx, s.db,
		`SELECT `+trackingKeyColumns+` FROM tracking_keys WHERE key_hash = $1`, hash)
	if errors.Is(err, ErrNotFound) {
		return nil, domain.ErrTrackingKeyNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("find tracking key: %w", err)
	}

	keys := []domain.TrackingKey{key}
	if err := s.loadCreators(ctx, keys); err != nil {
		return nil, err
	}

	return &keys[0], nil
}

// Touch sets the key's last use.
func (s *TrackingKeyStore) Touch(ctx context.Context, id uuid.UUID, at time.Time) error {
	if _, err := s.db.Exec(ctx, `UPDATE tracking_keys SET last_used_at = $2 WHERE id = $1`, id, at); err != nil {
		return fmt.Errorf("touch tracking key %s: %w", id, err)
	}

	return nil
}

func (s *TrackingKeyStore) loadCreators(ctx context.Context, keys []domain.TrackingKey) error {
	ids := make([]*uint, len(keys))
	for i := range keys {
		ids[i] = keys[i].CreatedByID
	}

	users, err := usersByID(ctx, s.db, setIDs(ids...))
	if err != nil {
		return err
	}

	for i := range keys {
		keys[i].CreatedBy = users.get(keys[i].CreatedByID)
	}

	return nil
}
