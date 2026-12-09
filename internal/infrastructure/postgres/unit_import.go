package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nilswitt.dev/tmd-units/internal/domain"
)

// Import creates or updates a unit for each row, all in one transaction: on
// any error nothing is imported, and the error names the row's line. A row
// updates the unit with its ID or, failing that, its name, and creates a new
// unit otherwise. Units synced from another instance can't be imported over
// (domain.ErrUnitSynced). Group names must exist (domain.ErrGroupNotFound).
// The returned units are the rows as the import found or created them,
// without their relations.
func (s *UnitStore) Import(ctx context.Context, rows []domain.ImportRow, by *domain.User) ([]domain.ImportedUnit, error) {
	var result []domain.ImportedUnit

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		groupIDs, err := groupIDsByName(ctx, tx, rows)
		if err != nil {
			return err
		}

		seen := map[uuid.UUID]int{}

		for _, row := range rows {
			item, err := importRow(ctx, tx, row, groupIDs, by)
			if err != nil {
				return fmt.Errorf("line %d: %w", row.Line, err)
			}

			if prev, dup := seen[item.Unit.ID]; dup {
				return fmt.Errorf("line %d: %w: the unit was already imported in line %d", row.Line, domain.ErrInvalidCSV, prev)
			}

			seen[item.Unit.ID] = row.Line
			result = append(result, item)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

// importRow creates or updates the unit of row within tx.
func importRow(ctx context.Context, tx pgx.Tx, row domain.ImportRow, groupIDs map[string]uint, by *domain.User) (domain.ImportedUnit, error) {
	var ids []uint
	if row.Groups != nil {
		ids = []uint{}
		for _, name := range row.Groups {
			ids = append(ids, groupIDs[name])
		}
	}

	patch := func(in *domain.UnitInput) {
		in.Name = row.Name
		if row.TacticalName != nil {
			in.TacticalName = *row.TacticalName
		}

		if row.Symbol != nil {
			in.Symbol = *row.Symbol
		}

		if row.Attributes != nil {
			in.Attributes = *row.Attributes
		}

		if ids != nil {
			in.GroupIDs = ids
		}
	}

	existing, err := findImportTarget(ctx, tx, row)
	if err != nil {
		return domain.ImportedUnit{}, err
	}

	if existing == nil {
		var in domain.UnitInput
		patch(&in)

		unit, err := createTx(ctx, tx, in, by)
		if err != nil {
			return domain.ImportedUnit{}, err
		}

		return domain.ImportedUnit{Unit: unit, Created: true}, nil
	}

	changed, err := patchTx(ctx, tx, existing.ID, patch, by)
	if err != nil {
		return domain.ImportedUnit{}, err
	}

	return domain.ImportedUnit{Unit: existing, Changed: changed}, nil
}

// findImportTarget returns the unit with row's ID or, failing that, its name,
// or nil if there is none.
func findImportTarget(ctx context.Context, tx pgx.Tx, row domain.ImportRow) (*domain.Unit, error) {
	if row.ID != uuid.Nil {
		unit, err := getUnit(ctx, tx, row.ID, "")
		if err == nil {
			return &unit, nil
		}

		if !errors.Is(err, domain.ErrUnitNotFound) {
			return nil, err
		}
	}

	unit, err := One[domain.Unit](ctx, tx, `SELECT `+unitColumns+` FROM units WHERE name = $1`, strings.TrimSpace(row.Name))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("get unit %q: %w", row.Name, err)
	}

	return &unit, nil
}

// groupIDsByName looks up the groups the rows name, returning
// domain.ErrGroupNotFound with the line of the first unknown one.
func groupIDsByName(ctx context.Context, tx pgx.Tx, rows []domain.ImportRow) (map[string]uint, error) {
	var names []string

	for _, row := range rows {
		for _, name := range row.Groups {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}

	ids := map[string]uint{}
	if len(names) == 0 {
		return ids, nil
	}

	groups, err := All[domain.Group](ctx, tx, `SELECT `+groupColumns+` FROM groups WHERE name = ANY($1)`, names)
	if err != nil {
		return nil, fmt.Errorf("find groups: %w", err)
	}

	for _, g := range groups {
		ids[g.Name] = g.ID
	}

	for _, row := range rows {
		for _, name := range row.Groups {
			if _, ok := ids[name]; !ok {
				return nil, fmt.Errorf("line %d: %w: %q", row.Line, domain.ErrGroupNotFound, name)
			}
		}
	}

	return ids, nil
}
