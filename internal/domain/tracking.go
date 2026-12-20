package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// MaxTrackingKeyLabelLength is the most characters a tracking key's label
// may have.
const MaxTrackingKeyLabelLength = 100

var (
	// ErrTrackingKeyNotFound means there is no tracking key with that ID for
	// the unit, or none with that key.
	ErrTrackingKeyNotFound = errors.New("tracking key not found")
	// ErrInvalidTrackingKey means a tracking key's label is too long.
	ErrInvalidTrackingKey = errors.New("invalid tracking key")
)

// TrackingKey lets a tracking app report a unit's position with the OsmAnd
// protocol: the app sends the key as its device ID. Only the key's SHA-256
// is stored.
type TrackingKey struct {
	ID      uuid.UUID `db:"id"`
	UnitID  uuid.UUID `db:"unit_id"`
	KeyHash []byte    `db:"key_hash"`
	// Label says which device uses the key.
	Label      string     `db:"label"`
	CreatedAt  time.Time  `db:"created_at"`
	LastUsedAt *time.Time `db:"last_used_at"`
	// CreatedByID is the user reports with the key act as; nil when that
	// user was deleted.
	CreatedByID *uint `db:"created_by_id"`
	CreatedBy   *User `db:"-"`
}
