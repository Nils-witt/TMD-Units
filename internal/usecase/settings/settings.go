// Package settings keeps the instance-wide settings administrators change in
// the web UI. They are kept in memory as well, since the
// Content-Security-Policy of every response depends on them.
package settings

import (
	"context"
	"fmt"
	"sync"

	"nilswitt.dev/tmd-units/internal/domain"
)

// Store keeps the settings.
type Store interface {
	// Load returns the stored settings; unset ones are zero.
	Load(ctx context.Context) (domain.Settings, error)
	// Save stores in.
	Save(ctx context.Context, in domain.Settings) error
}

// Service keeps the settings in the store and caches the current ones.
type Service struct {
	store Store

	mu      sync.RWMutex
	current domain.Settings
}

// NewService loads the stored settings.
func NewService(ctx context.Context, store Store) (*Service, error) {
	current, err := store.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("load settings: %w", err)
	}

	return &Service{store: store, current: current}, nil
}

// Reload reads the settings again, after a read-only cache got new ones from
// the cloud.
func (s *Service) Reload(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, err := s.store.Load(ctx)
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}

	s.current = current

	return nil
}

// Get returns the current settings.
func (s *Service) Get() domain.Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.current
}

// Update validates and stores in, returning the names (as in the API) of the
// fields that changed. Invalid settings wrap domain.ErrInvalidSettings.
func (s *Service) Update(ctx context.Context, in domain.Settings) ([]string, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if in == s.current {
		return nil, nil
	}

	if err := s.store.Save(ctx, in); err != nil {
		return nil, fmt.Errorf("store settings: %w", err)
	}

	s.current = in

	return []string{"mapStyleUrl"}, nil
}
