package http

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-kit/tokens"

	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
)

// notificationEventsPath is the stream of notifications, the only route
// notification receivers may use.
const notificationEventsPath = "/api/notifications/events"

const (
	// maxNotificationReplay bounds how far back ?since= replays: a system
	// that was away for longer has no use for the older notifications.
	maxNotificationReplay = 24 * time.Hour
	// notificationReplayOverlap is replayed before since as well: a
	// notification's updatedAt is set before its transaction commits, so one
	// that commits late can be older than one the client already has.
	notificationReplayOverlap = 10 * time.Second
)

type createNotificationReceiverRequest struct {
	Name string `json:"name"`
}

// handleCreateNotificationReceiver creates the service account of a
// third-party system that may only receive notifications. Its tokens come
// from tmd-kit's service account routes, like any other's.
func (s *Server) handleCreateNotificationReceiver(w http.ResponseWriter, r *http.Request) {
	var req createNotificationReceiverRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	user, err := s.auth.CreateNotificationReceiver(r.Context(), req.Name)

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

	slog.Info("notification receiver created", "by", auth.UserFromContext(r.Context()).Username, "user", user.Username)
	s.record(r, audit.Entry{
		Action: audit.ActionUserCreate, TargetType: audit.TargetUser, TargetID: formatID(user.ID), TargetName: user.Username,
		Details: map[string]any{"notificationsOnly": true},
	})
	writeJSON(w, http.StatusCreated, s.toUserResponse(user))
}

// notificationEventMessage is one message on the stream of notifications.
// Receivers can't look units up, so it carries the unit's name.
type notificationEventMessage struct {
	Type         domain.EventType     `json:"type"`
	Unit         notifiedUnit         `json:"unit"`
	Notification receivedNotification `json:"notification"`
}

type notifiedUnit struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// receivedNotification is a notification as a third-party system gets it:
// notificationResponse without this server's users.
type receivedNotification struct {
	ID          uuid.UUID                  `json:"id"`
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
}

func toNotificationEventMessage(n *domain.UnitNotification) notificationEventMessage {
	msg := notificationEventMessage{
		Type: domain.EventNotification,
		Unit: notifiedUnit{ID: n.UnitID},
		Notification: receivedNotification{
			ID: n.ID, Kind: n.Kind, Lat: n.Latitude, Lon: n.Longitude, Title: n.Title, Address: n.Address, Details: n.Details,
			ReferenceID: n.ReferenceID, Changed: n.Changed, Timestamp: n.Timestamp, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt,
		},
	}
	if n.Unit != nil {
		msg.Unit.Name = n.Unit.Name
	}

	return msg
}

// handleNotificationEvents upgrades to a WebSocket and pushes every
// notification sent to any unit, of the kinds in the kinds parameter if
// given, and first those since the since parameter, if given.
func (s *Server) handleNotificationEvents(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	since, err := parseNotificationsSince(query.Get("since"), time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, "since must be an RFC 3339 timestamp")
		return
	}

	kinds, err := parseNotificationKinds(query.Get("kinds"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Subscribe before reading the missed notifications, so none falls in
	// between.
	events, unsubscribe := s.units.Subscribe()
	defer unsubscribe()

	var missed []domain.UnitNotification

	if !since.IsZero() {
		if missed, err = s.units.NotificationsChangedAfter(r.Context(), since, kinds); err != nil {
			writeUnitError(w, err)
			return
		}
	}

	s.serveEvents(w, r, events, newNotificationStream(missed, kinds))
}

// parseNotificationsSince returns the time to replay notifications from, or
// zero for none.
func parseNotificationsSince(raw string, now time.Time) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}

	since, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, err
	}

	since = since.Add(-notificationReplayOverlap)
	if oldest := now.Add(-maxNotificationReplay); since.Before(oldest) {
		return oldest, nil
	}

	return since, nil
}

// parseNotificationKinds parses a comma-separated list; blank means every
// kind, returned as nil. An unknown kind is an error rather than a stream
// that stays silent.
func parseNotificationKinds(raw string) ([]domain.NotificationKind, error) {
	if raw == "" {
		return nil, nil
	}

	names := strings.Split(raw, ",")
	kinds := make([]domain.NotificationKind, len(names))

	for i, name := range names {
		kinds[i] = domain.NotificationKind(strings.TrimSpace(name))
		if !kinds[i].Valid() {
			return nil, fmt.Errorf("unknown kind %q", name)
		}
	}

	return kinds, nil
}

// newNotificationStream sends the missed notifications, then each new one of
// kinds, or of any kind without them, that is not among those already.
func newNotificationStream(missed []domain.UnitNotification, kinds []domain.NotificationKind) eventStream {
	stream := eventStream{name: "notification stream", backlog: make([]any, len(missed))}
	replayed := make(map[uuid.UUID]time.Time, len(missed))

	for i := range missed {
		stream.backlog[i] = toNotificationEventMessage(&missed[i])
		replayed[missed[i].ID] = missed[i].UpdatedAt
	}

	stream.message = func(ev domain.Event) (any, bool) {
		n := ev.Notification
		if ev.Type != domain.EventNotification || n == nil {
			return nil, false
		}

		if len(kinds) > 0 && !slices.Contains(kinds, n.Kind) {
			return nil, false
		}

		if at, ok := replayed[n.ID]; ok && !n.UpdatedAt.After(at) {
			return nil, false
		}

		return toNotificationEventMessage(n), true
	}

	return stream
}
