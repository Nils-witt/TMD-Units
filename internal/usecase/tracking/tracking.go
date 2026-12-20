// Package tracking manages the keys that tracking apps report units'
// positions with, and takes their reports (the OsmAnd protocol, see
// domain.ParseOsmAndReport).
package tracking

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-units/internal/domain"
)

// KeyPrefix starts every tracking key, so secret scanners can find leaked
// ones and people can tell them from the API tokens (tmd_units_api_…).
const KeyPrefix = "tmd_units_osmand_"

// keyBytes is the key's entropy: 256 bits, like the API tokens'.
const keyBytes = 32

// touchInterval is how stale a key's last use may get before a report
// writes it again: reports come every few seconds, and the last use needs
// no better precision than that.
const touchInterval = time.Minute

// Store keeps the tracking keys.
type Store interface {
	// Create stores key for its local unit. A missing unit is
	// domain.ErrUnitNotFound, a mirrored one domain.ErrUnitSynced.
	Create(ctx context.Context, key *domain.TrackingKey) error
	// List returns the unit's keys with their creators, oldest first.
	List(ctx context.Context, unitID uuid.UUID) ([]domain.TrackingKey, error)
	// Delete removes the unit's key with id and returns it, or
	// domain.ErrTrackingKeyNotFound.
	Delete(ctx context.Context, unitID, id uuid.UUID) (*domain.TrackingKey, error)
	// FindByHash returns the key with this SHA-256 and its creator, or
	// domain.ErrTrackingKeyNotFound.
	FindByHash(ctx context.Context, hash []byte) (*domain.TrackingKey, error)
	// Touch sets the key's last use.
	Touch(ctx context.Context, id uuid.UUID, at time.Time) error
}

// Reporter takes the reports; units.Service is one.
type Reporter interface {
	ReportPosition(ctx context.Context, unitID uuid.UUID, pos *domain.Position, attrs []domain.UnitAttribute, by *domain.User) error
}

// Service manages tracking keys and takes the reports made with them.
type Service struct {
	store    Store
	reporter Reporter
	now      func() time.Time
}

// NewService returns a Service on store that hands reports to reporter.
func NewService(store Store, reporter Reporter) *Service {
	return &Service{store: store, reporter: reporter, now: time.Now}
}

// Create makes a new key for the unit and returns it with the secret key
// itself, which is not stored and can't be shown again.
func (s *Service) Create(ctx context.Context, unitID uuid.UUID, label string, by *domain.User) (*domain.TrackingKey, string, error) {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > domain.MaxTrackingKeyLabelLength || strings.ContainsFunc(label, isControl) {
		return nil, "", domain.ErrInvalidTrackingKey
	}

	secret, err := newKey()
	if err != nil {
		return nil, "", err
	}

	key := &domain.TrackingKey{
		ID:        uuid.New(),
		UnitID:    unitID,
		KeyHash:   HashKey(secret),
		Label:     label,
		CreatedAt: s.now().UTC(),
	}
	if by != nil {
		key.CreatedByID = &by.ID
		key.CreatedBy = by
	}

	if err := s.store.Create(ctx, key); err != nil {
		return nil, "", err
	}

	return key, secret, nil
}

// List returns the unit's keys, oldest first.
func (s *Service) List(ctx context.Context, unitID uuid.UUID) ([]domain.TrackingKey, error) {
	return s.store.List(ctx, unitID)
}

// Delete revokes the unit's key with id and returns it.
func (s *Service) Delete(ctx context.Context, unitID, id uuid.UUID) (*domain.TrackingKey, error) {
	return s.store.Delete(ctx, unitID, id)
}

// Report takes a tracking app's report for key's unit (see Authenticate),
// acting as the key's creator.
func (s *Service) Report(ctx context.Context, key *domain.TrackingKey, report domain.OsmAndReport) error {
	return s.reporter.ReportPosition(ctx, key.UnitID, report.Position, report.Attributes, key.CreatedBy)
}

// Authenticate returns the key secret belongs to, recording its use, or
// domain.ErrTrackingKeyNotFound.
func (s *Service) Authenticate(ctx context.Context, secret string) (*domain.TrackingKey, error) {
	if !strings.HasPrefix(secret, KeyPrefix) {
		return nil, domain.ErrTrackingKeyNotFound
	}

	key, err := s.store.FindByHash(ctx, HashKey(secret))
	if err != nil {
		return nil, err
	}

	now := s.now()
	if key.LastUsedAt == nil || now.Sub(*key.LastUsedAt) >= touchInterval {
		// The report counts even when its use can't be recorded.
		if err := s.store.Touch(ctx, key.ID, now.UTC()); err != nil {
			slog.WarnContext(ctx, "record tracking key use", "key", key.ID, "error", err)
		}
	}

	return key, nil
}

// HashKey returns the SHA-256 a key is stored and looked up by. The keys
// carry 256 random bits, so a fast unsalted hash is enough: there is nothing
// to guess.
func HashKey(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))

	return sum[:]
}

func newKey() (string, error) {
	b := make([]byte, keyBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate tracking key: %w", err)
	}

	return KeyPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }
