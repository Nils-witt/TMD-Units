package units

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-units/internal/domain"
)

// ReportPosition takes a tracking app's report for the unit: pos (nil when
// the app had no valid fix) and the attributes it reported, which replace
// those it reported before (see domain.MergeReportedAttributes). by is the
// user the report acts as, nil when there is none.
//
// Apps queue reports while offline and send them later, so a position
// measured before the unit's current one is only added to the history: it
// changes neither the unit nor its attributes, which belong to that later
// position, and wakes up no event stream.
func (s *Service) ReportPosition(ctx context.Context, id uuid.UUID, pos *domain.Position, attrs []domain.UnitAttribute, by *domain.User) error {
	outdated := false

	changed, err := s.store.Patch(ctx, id, func(in *domain.UnitInput) {
		if pos != nil && in.Position != nil && pos.Timestamp.Before(in.Position.Timestamp) {
			outdated = true

			return
		}

		if pos != nil {
			in.Position = pos
		}

		var dropped int

		in.Attributes, dropped = domain.MergeReportedAttributes(in.Attributes, attrs)
		if dropped > 0 {
			slog.DebugContext(ctx, "reported attributes over the limit dropped", "unit", id, "dropped", dropped)
		}
	}, by)
	if err != nil {
		return err
	}

	if outdated {
		return s.recordOutdated(ctx, id, *pos, by)
	}

	if len(changed) == 0 {
		return nil
	}

	updated, err := s.store.Get(ctx, id)
	if err != nil {
		return err
	}

	s.events.Publish(domain.Event{Type: domain.EventUpdated, ID: id, Unit: updated})

	return nil
}

func (s *Service) recordOutdated(ctx context.Context, id uuid.UUID, pos domain.Position, by *domain.User) error {
	if err := domain.ValidatePosition(pos); err != nil {
		return err
	}

	return s.store.InsertHistoryPosition(ctx, id, pos, by)
}
