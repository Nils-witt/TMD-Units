package http

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-kit/tokens"

	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
)

// alarmEventsPath is the alarm stream, the only route alarm receivers may use.
const alarmEventsPath = "/api/alarms/events"

const (
	// maxAlarmReplay bounds how far back ?since= replays: a system that was
	// away for longer has no use for the older alarms.
	maxAlarmReplay = 24 * time.Hour
	// alarmReplayOverlap is replayed before since as well: an alarm's
	// updatedAt is set before its transaction commits, so one that commits
	// late can be older than an alarm the client already has.
	alarmReplayOverlap = 10 * time.Second
)

type createAlarmReceiverRequest struct {
	Name string `json:"name"`
}

// handleCreateAlarmReceiver creates the service account of a third-party
// system that may only receive alarms. Its tokens come from tmd-kit's
// service account routes, like any other's.
func (s *Server) handleCreateAlarmReceiver(w http.ResponseWriter, r *http.Request) {
	var req createAlarmReceiverRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	user, err := s.auth.CreateAlarmReceiver(r.Context(), req.Name)

	switch {
	case errors.Is(err, tokens.ErrInvalid):
		writeError(w, http.StatusBadRequest, "the name must be a lowercase letter, then up to 62 lowercase letters, digits and dashes")
		return
	case errors.Is(err, accounts.ErrServiceAccountExists):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		writeUserError(w, err)
		return
	}

	slog.Info("alarm receiver created", "by", auth.UserFromContext(r.Context()).Username, "user", user.Username)
	s.record(r, audit.Entry{
		Action: audit.ActionUserCreate, TargetType: audit.TargetUser, TargetID: formatID(user.ID), TargetName: user.Username,
		Details: map[string]any{"alarmsOnly": true},
	})
	writeJSON(w, http.StatusCreated, s.toUserResponse(user))
}

// alarmEventMessage is one message on the alarm stream. Receivers can't look
// units up, so it carries the unit's name.
type alarmEventMessage struct {
	Type  string        `json:"type"`
	Unit  alarmedUnit   `json:"unit"`
	Alarm receivedAlarm `json:"alarm"`
}

type alarmedUnit struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// receivedAlarm is an alarm as a third-party system gets it: alarmResponse
// without this server's users.
type receivedAlarm struct {
	ID          uuid.UUID `json:"id"`
	Lat         float64   `json:"lat"`
	Lon         float64   `json:"lon"`
	Title       string    `json:"title"`
	Address     *string   `json:"address"`
	Details     *string   `json:"details"`
	ReferenceID *string   `json:"referenceId"`
	Timestamp   time.Time `json:"timestamp"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func toAlarmEventMessage(a *domain.UnitNotification) alarmEventMessage {
	msg := alarmEventMessage{
		Type: alarmMessageType,
		Unit: alarmedUnit{ID: a.UnitID},
		Alarm: receivedAlarm{
			ID: a.ID, Lat: *a.Latitude, Lon: *a.Longitude, Title: *a.Title, Address: a.Address, Details: a.Details,
			ReferenceID: a.ReferenceID, Timestamp: a.Timestamp, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		},
	}
	if a.Unit != nil {
		msg.Unit.Name = a.Unit.Name
	}

	return msg
}

// handleAlarmEvents upgrades to a WebSocket and pushes every alarm sent to
// any unit, first those since the since parameter, if given.
func (s *Server) handleAlarmEvents(w http.ResponseWriter, r *http.Request) {
	since, err := parseAlarmsSince(r.URL.Query().Get("since"), time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, "since must be an RFC 3339 timestamp")
		return
	}

	// Subscribe before reading the missed alarms, so none falls in between.
	events, unsubscribe := s.units.Subscribe()
	defer unsubscribe()

	var missed []domain.UnitNotification

	if !since.IsZero() {
		if missed, err = s.units.NotificationsChangedAfter(r.Context(), since, []domain.NotificationKind{domain.NotificationAlarm}); err != nil {
			writeUnitError(w, err)
			return
		}
	}

	s.serveEvents(w, r, events, newAlarmStream(missed))
}

// parseAlarmsSince returns the time to replay alarms from, or zero for none.
func parseAlarmsSince(raw string, now time.Time) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}

	since, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, err
	}

	since = since.Add(-alarmReplayOverlap)
	if oldest := now.Add(-maxAlarmReplay); since.Before(oldest) {
		return oldest, nil
	}

	return since, nil
}

// newAlarmStream sends the missed alarms, then each alarm event that is not
// among them already.
func newAlarmStream(missed []domain.UnitNotification) eventStream {
	stream := eventStream{name: "alarm stream", backlog: make([]any, len(missed))}
	replayed := make(map[uuid.UUID]time.Time, len(missed))

	for i := range missed {
		stream.backlog[i] = toAlarmEventMessage(&missed[i])
		replayed[missed[i].ID] = missed[i].UpdatedAt
	}

	stream.message = func(ev domain.Event) (any, bool) {
		if !isAlarm(ev) {
			return nil, false
		}

		if at, ok := replayed[ev.Notification.ID]; ok && !ev.Notification.UpdatedAt.After(at) {
			return nil, false
		}

		return toAlarmEventMessage(ev.Notification), true
	}

	return stream
}
