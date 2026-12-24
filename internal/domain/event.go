package domain

import "github.com/google/uuid"

// EventType is the kind of change an Event reports.
type EventType string

// Event types.
const (
	EventCreated EventType = "created"
	EventUpdated EventType = "updated"
	EventDeleted EventType = "deleted"
	// EventNotification reports a notification sent to the unit ID, new or
	// updated (see Notify in usecase/units); the unit itself is unchanged.
	EventNotification EventType = "notification"
)

// Event describes a change to a unit. Unit is set for EventCreated and
// EventUpdated, Notification for EventNotification.
type Event struct {
	Type         EventType
	ID           uuid.UUID
	Unit         *Unit
	Notification *UnitNotification
}
