package units

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-units/internal/domain"
)

// alarmMaxAge keeps a cache that was away from raising alarms that are over.
const alarmMaxAge = 5 * time.Minute

// Replicated publishes the changes that reach a read-only cache through its
// database rather than through the Service. It is not safe for concurrent
// use.
type Replicated struct {
	units *Service
	now   func() time.Time

	known map[uuid.UUID]domain.Unit
	// alarmsAt is when the newest alarm known was changed.
	alarmsAt time.Time
}

// NewReplicated returns a Replicated that takes the stored units as known.
func NewReplicated(ctx context.Context, units *Service) (*Replicated, error) {
	r := &Replicated{units: units, now: time.Now}

	list, err := units.store.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the units: %w", err)
	}

	r.known = byID(list)

	if _, err := r.newAlarms(ctx); err != nil {
		return nil, err
	}

	return r, nil
}

func byID(list []domain.Unit) map[uuid.UUID]domain.Unit {
	out := make(map[uuid.UUID]domain.Unit, len(list))
	for i := range list {
		out[list[i].ID] = list[i]
	}

	return out
}

// PublishUnits publishes how the stored units differ from the known ones.
func (r *Replicated) PublishUnits(ctx context.Context) error {
	list, err := r.units.store.List(ctx)
	if err != nil {
		return fmt.Errorf("list the units: %w", err)
	}

	before := r.known
	r.known = byID(list)

	for i := range list {
		unit := &list[i]

		old, ok := before[unit.ID]
		if !ok || !reflect.DeepEqual(old, *unit) {
			r.units.publishWrite(!ok, unit)
		}
	}

	for id := range before {
		if _, ok := r.known[id]; !ok {
			r.units.events.Publish(domain.Event{Type: domain.EventDeleted, ID: id})
		}
	}

	return nil
}

// PublishAlarms publishes the recent alarms not known yet, oldest first.
func (r *Replicated) PublishAlarms(ctx context.Context) error {
	alarms, err := r.newAlarms(ctx)
	if err != nil {
		return err
	}

	for i := range alarms {
		if alarm := &alarms[i]; r.now().Sub(alarm.UpdatedAt) < alarmMaxAge {
			r.units.events.Publish(domain.Event{Type: domain.EventAlarm, ID: alarm.UnitID, Alarm: alarm})
		}
	}

	return nil
}

func (r *Replicated) newAlarms(ctx context.Context) ([]domain.UnitAlarm, error) {
	alarms, err := r.units.store.AlarmsChangedAfter(ctx, r.alarmsAt)
	if err != nil {
		return nil, fmt.Errorf("list the new alarms: %w", err)
	}

	if len(alarms) > 0 {
		r.alarmsAt = alarms[len(alarms)-1].UpdatedAt
	}

	return alarms, nil
}
