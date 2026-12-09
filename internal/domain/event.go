package domain

import "github.com/google/uuid"

// EventType is the kind of change an Event reports.
type EventType string

// Event types.
const (
	EventCreated EventType = "created"
	EventUpdated EventType = "updated"
	EventDeleted EventType = "deleted"
	// EventAlarm reports an alarm sent to the unit ID, new or updated (see
	// RecordAlarm in usecase/units); the unit itself is unchanged.
	EventAlarm EventType = "alarm"
)

// Event describes a change to a unit. Unit is set for EventCreated and
// EventUpdated, Alarm for EventAlarm.
type Event struct {
	Type  EventType
	ID    uuid.UUID
	Unit  *Unit
	Alarm *UnitAlarm
}
