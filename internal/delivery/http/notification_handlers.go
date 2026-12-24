package http

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/usecase/audit"

	"github.com/google/uuid"
)

// notificationRequest is the body of POST /api/units/{id}/notifications. The
// kind decides which fields it needs (domain.NormalizeNotification).
type notificationRequest struct {
	Kind        domain.NotificationKind    `json:"kind"`
	Lat         *float64                   `json:"lat"`
	Lon         *float64                   `json:"lon"`
	Title       *string                    `json:"title"`
	Address     *string                    `json:"address"`
	Details     *string                    `json:"details"`
	ReferenceID *string                    `json:"referenceId"`
	Changed     []domain.NotificationField `json:"changed"`
	// Timestamp is when the alarm was raised, or the mission changed; omitted
	// means now.
	Timestamp *time.Time `json:"timestamp"`
}

func (r *notificationRequest) input() domain.NotificationInput {
	in := domain.NotificationInput{
		Kind: r.Kind, Latitude: r.Lat, Longitude: r.Lon, Title: r.Title,
		Address: r.Address, Details: r.Details, ReferenceID: r.ReferenceID, Changed: r.Changed,
	}
	if r.Timestamp != nil {
		in.Timestamp = *r.Timestamp
	}

	return in
}

// alarmRequest is the body of the deprecated POST /api/units/{id}/alarms.
type alarmRequest struct {
	Lat         *float64   `json:"lat"`
	Lon         *float64   `json:"lon"`
	Title       *string    `json:"title"`
	Address     *string    `json:"address"`
	Details     *string    `json:"details"`
	ReferenceID *string    `json:"referenceId"`
	Timestamp   *time.Time `json:"timestamp"`
}

type notificationResponse struct {
	ID          uuid.UUID                  `json:"id"`
	UnitID      uuid.UUID                  `json:"unitId"`
	Kind        domain.NotificationKind    `json:"kind"`
	Lat         *float64                   `json:"lat"`
	Lon         *float64                   `json:"lon"`
	Title       *string                    `json:"title"`
	Address     *string                    `json:"address"`
	Details     *string                    `json:"details"`
	ReferenceID *string                    `json:"referenceId"`
	Changed     []domain.NotificationField `json:"changed"`
	Timestamp   time.Time                  `json:"timestamp"`
	CreatedAt   time.Time                  `json:"createdAt"`
	UpdatedAt   time.Time                  `json:"updatedAt"`
	CreatedBy   *userRefResponse           `json:"createdBy"`
	UpdatedBy   *userRefResponse           `json:"updatedBy"`
}

func toNotificationResponse(n *domain.UnitNotification) notificationResponse {
	return notificationResponse{
		ID: n.ID, UnitID: n.UnitID, Kind: n.Kind, Lat: n.Latitude, Lon: n.Longitude, Title: n.Title,
		Address: n.Address, Details: n.Details, ReferenceID: n.ReferenceID, Changed: n.Changed, Timestamp: n.Timestamp,
		CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt,
		CreatedBy: toUserRef(n.CreatedBy), UpdatedBy: toUserRef(n.UpdatedBy),
	}
}

// alarmResponse is an alarm on the deprecated alarm routes.
type alarmResponse struct {
	ID          uuid.UUID        `json:"id"`
	UnitID      uuid.UUID        `json:"unitId"`
	Lat         float64          `json:"lat"`
	Lon         float64          `json:"lon"`
	Title       string           `json:"title"`
	Address     *string          `json:"address"`
	Details     *string          `json:"details"`
	ReferenceID *string          `json:"referenceId"`
	Timestamp   time.Time        `json:"timestamp"`
	CreatedAt   time.Time        `json:"createdAt"`
	UpdatedAt   time.Time        `json:"updatedAt"`
	CreatedBy   *userRefResponse `json:"createdBy"`
	UpdatedBy   *userRefResponse `json:"updatedBy"`
}

// toAlarmResponse converts a, which must be an alarm: those have a position
// and a title.
func toAlarmResponse(a *domain.UnitNotification) alarmResponse {
	return alarmResponse{
		ID: a.ID, UnitID: a.UnitID, Lat: *a.Latitude, Lon: *a.Longitude, Title: *a.Title,
		Address: a.Address, Details: a.Details, ReferenceID: a.ReferenceID, Timestamp: a.Timestamp,
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		CreatedBy: toUserRef(a.CreatedBy), UpdatedBy: toUserRef(a.UpdatedBy),
	}
}

// handleCreateUnitNotification stores a notification for the unit: 201 for a
// new one, 200 when it replaced the one it repeats.
func (s *Server) handleCreateUnitNotification(w http.ResponseWriter, r *http.Request) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	var req notificationRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	if n, status, ok := s.notify(w, r, id, req.input()); ok {
		writeJSON(w, status, toNotificationResponse(n))
	}
}

// handleCreateUnitAlarm is handleCreateUnitNotification for alarms, as
// clients from before the other kinds send them.
func (s *Server) handleCreateUnitAlarm(w http.ResponseWriter, r *http.Request) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	var req alarmRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	alarm := notificationRequest{
		Kind: domain.NotificationAlarm, Lat: req.Lat, Lon: req.Lon, Title: req.Title,
		Address: req.Address, Details: req.Details, ReferenceID: req.ReferenceID, Timestamp: req.Timestamp,
	}

	if n, status, ok := s.notify(w, r, id, alarm.input()); ok {
		writeJSON(w, status, toAlarmResponse(n))
	}
}

// notify stores and records in for the unit id and returns the status to
// answer with, or answers with the error itself and returns false.
func (s *Server) notify(w http.ResponseWriter, r *http.Request, id uuid.UUID, in domain.NotificationInput) (*domain.UnitNotification, int, bool) {
	current := auth.UserFromContext(r.Context())

	n, created, err := s.units.Notify(r.Context(), id, in, current)
	if err != nil {
		writeUnitError(w, err)
		return nil, 0, false
	}

	action, status := audit.ActionUnitNotificationUpdate, http.StatusOK
	if created {
		action, status = audit.ActionUnitNotificationCreate, http.StatusCreated
	}

	slog.Info("unit notified", "by", current.Username, "unit", n.Unit.Name, "kind", n.Kind, "notification", n.ID, "created", created)

	details := map[string]any{"notificationId": n.ID.String(), "kind": n.Kind}
	if n.Title != nil {
		details["title"] = *n.Title
	}

	if n.ReferenceID != nil {
		details["referenceId"] = *n.ReferenceID
	}

	s.record(r, audit.Entry{
		Action: action, TargetType: audit.TargetUnit, TargetID: id.String(), TargetName: n.Unit.Name,
		Details: details,
	})

	return n, status, true
}

// handleListUnitNotifications lists the unit's notifications, newest first,
// with the limit, since and to parameters of the position history and kind.
func (s *Server) handleListUnitNotifications(w http.ResponseWriter, r *http.Request) {
	var kinds []domain.NotificationKind

	if raw := r.URL.Query().Get("kind"); raw != "" {
		kind := domain.NotificationKind(raw)
		if !kind.Valid() {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown kind %q", raw))
			return
		}

		kinds = append(kinds, kind)
	}

	serveUnitHistory(w, r, s.notificationsOf(kinds...), toNotificationResponse)
}

func (s *Server) handleListUnitAlarms(w http.ResponseWriter, r *http.Request) {
	serveUnitHistory(w, r, s.notificationsOf(domain.NotificationAlarm), toAlarmResponse)
}

// notificationsOf returns the list function serveUnitHistory needs for the
// notifications of kinds, or of every kind without them.
func (s *Server) notificationsOf(kinds ...domain.NotificationKind) func(context.Context, uuid.UUID, int, time.Time, time.Time) ([]domain.UnitNotification, error) {
	return func(ctx context.Context, id uuid.UUID, limit int, since, to time.Time) ([]domain.UnitNotification, error) {
		return s.units.Notifications(ctx, id, domain.NotificationFilter{Kinds: kinds, Limit: limit, Since: since, To: to})
	}
}
