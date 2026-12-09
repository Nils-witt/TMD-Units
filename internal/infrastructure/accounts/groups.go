package accounts

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
)

// ListGroups returns all groups by name, each with its members by username
// and its units by name.
func (s *Service) ListGroups(ctx context.Context) ([]domain.Group, error) {
	groups, err := postgres.All[domain.Group](ctx, s.db, `SELECT `+groupColumns+` FROM groups ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}

	type member struct {
		GroupID uint `db:"group_id"`
		domain.User
	}

	members, err := postgres.All[member](ctx, s.db, `
		SELECT ug.group_id, `+userColumnsOf+`
		FROM user_groups ug JOIN users u ON u.id = ug.user_id
		ORDER BY u.username`)
	if err != nil {
		return nil, fmt.Errorf("list group members: %w", err)
	}

	type assigned struct {
		GroupID uint      `db:"group_id"`
		ID      uuid.UUID `db:"id"`
		Name    string    `db:"name"`
	}
	// The group list only shows the units' names.
	units, err := postgres.All[assigned](ctx, s.db, `
		SELECT ug.group_id, u.id, u.name
		FROM unit_groups ug JOIN units u ON u.id = ug.unit_id
		ORDER BY u.name`)
	if err != nil {
		return nil, fmt.Errorf("list group units: %w", err)
	}

	index := make(map[uint]*domain.Group, len(groups))
	for i := range groups {
		groups[i].Users, groups[i].Units = []domain.User{}, []domain.Unit{}
		index[groups[i].ID] = &groups[i]
	}

	for _, m := range members {
		if g := index[m.GroupID]; g != nil {
			g.Users = append(g.Users, m.User)
		}
	}

	for _, u := range units {
		if g := index[u.GroupID]; g != nil {
			g.Units = append(g.Units, domain.Unit{ID: u.ID, Name: u.Name})
		}
	}

	return groups, nil
}
