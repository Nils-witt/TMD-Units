package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
	"nilswitt.dev/tmd-units/internal/domain"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"
)

const (
	// alarmMessageType is the type of an alarm on the event streams.
	alarmMessageType = "alarm"

	eventsWriteTimeout = 10 * time.Second
	eventsPingInterval = 30 * time.Second
	// eventsSessionCheck is how often a stream re-validates its session, so
	// a logout or expiry ends it too.
	eventsSessionCheck = time.Minute
)

// unitEventMessage is one message on the unit event stream. Unit is set for
// created and updated, Alarm for alarm, ID (the unit's) for every type.
type unitEventMessage struct {
	Type  string         `json:"type"`
	ID    uuid.UUID      `json:"id"`
	Unit  *unitResponse  `json:"unit,omitempty"`
	Alarm *alarmResponse `json:"alarm,omitempty"`
}

// handleUnitEvents upgrades to a WebSocket and pushes every unit change until
// the client leaves, the session ends or the server shuts down. The client
// only receives; anything it sends is ignored.
func (s *Server) handleUnitEvents(w http.ResponseWriter, r *http.Request) {
	// Subscribe before the upgrade so no change between the client's list
	// fetch and the first message is missed.
	events, unsubscribe := s.units.Subscribe()
	defer unsubscribe()

	s.serveEvents(w, r, events, eventStream{
		name: "unit event stream",
		message: func(ev domain.Event) (any, bool) {
			return toUnitEventMessage(ev), ev.Type != domain.EventNotification || isAlarm(ev)
		},
	})
}

// eventStream is what a WebSocket of serveEvents sends.
type eventStream struct {
	// name says in the log which stream it is.
	name string
	// backlog are the messages to send before the events.
	backlog []any
	// message returns the message for an event, or false to skip it.
	message func(ev domain.Event) (any, bool)
}

// serveEvents upgrades to a WebSocket and pushes stream's messages for events
// until the client leaves, the session ends or the server shuts down.
func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request, events <-chan domain.Event, stream eventStream) {
	s.streams.Add(1)
	defer s.streams.Done()

	log := slog.With("user", auth.UserFromContext(r.Context()).Username, "remote", r.RemoteAddr)

	// The client authenticates with the subprotocols "bearer, <token>"; the
	// browser fails the handshake unless the server selects one of them.
	// Upgrades from any origin are accepted: the token is never sent
	// ambiently (no cookies), so cross-site pages can't hijack a session.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:       []string{auth.WebSocketProtocol},
		InsecureSkipVerify: true,
	})
	if err != nil {
		log.Warn(stream.name+" rejected", "origin", r.Header.Get("Origin"), "err", err)
		return
	}
	// Closing twice is harmless and a failed close has no one left to tell.
	defer func() { _ = conn.CloseNow() }()

	start := time.Now()

	log.Info(stream.name + " opened")

	end := s.streamEvents(conn, r, events, stream)

	attrs := []any{"reason", end.reason, "duration", time.Since(start), "events", end.sent}
	if end.err != nil && !clientGone(end.err) {
		log.Warn(stream.name+" closed", append(attrs, "err", end.err)...)
		return
	}

	log.Info(stream.name+" closed", attrs...)
}

// streamEnd tells why an event stream ended.
type streamEnd struct {
	reason string
	// sent counts the messages delivered before the end.
	sent int
	err  error
}

func (s *Server) streamEvents(conn *websocket.Conn, r *http.Request, events <-chan domain.Event, stream eventStream) streamEnd {
	// ctx ends when the client closes or drops the connection.
	ctx := conn.CloseRead(r.Context())

	token := auth.TokenFromRequest(r)

	ping := time.NewTicker(eventsPingInterval)
	defer ping.Stop()

	sessionCheck := time.NewTicker(eventsSessionCheck)
	defer sessionCheck.Stop()

	sent, err := writeBacklog(ctx, conn, stream.backlog)
	if err != nil {
		return streamEnd{reason: "write failed", sent: sent, err: err}
	}

	for {
		select {
		case <-ctx.Done():
			return streamEnd{reason: "client closed", sent: sent}
		case <-s.shutdown:
			_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
			return streamEnd{reason: "server shutting down", sent: sent}
		case ev, ok := <-events:
			if !ok {
				// Fell behind and missed events; the client resyncs on reconnect.
				_ = conn.Close(websocket.StatusTryAgainLater, "too slow")
				return streamEnd{reason: "client too slow", sent: sent}
			}

			msg, ok := stream.message(ev)
			if !ok {
				continue
			}

			if err := writeEvent(ctx, conn, msg); err != nil {
				return streamEnd{reason: "write failed", sent: sent, err: err}
			}

			sent++
		case <-ping.C:
			if err := pingClient(ctx, conn); err != nil {
				return streamEnd{reason: "ping failed", sent: sent, err: err}
			}
		case <-sessionCheck.C:
			if _, err := s.auth.UserForToken(ctx, token); err != nil {
				_ = conn.Close(websocket.StatusPolicyViolation, "session ended")
				return streamEnd{reason: "session ended", sent: sent}
			}
		}
	}
}

// isAlarm reports whether ev is an alarm, the only kind of notification the
// streams send so far.
func isAlarm(ev domain.Event) bool {
	return ev.Notification != nil && ev.Notification.Kind == domain.NotificationAlarm
}

func toUnitEventMessage(ev domain.Event) unitEventMessage {
	msg := unitEventMessage{Type: string(ev.Type), ID: ev.ID}
	if ev.Unit != nil {
		resp := toUnitResponse(ev.Unit)
		msg.Unit = &resp
	}

	if isAlarm(ev) {
		resp := toAlarmResponse(ev.Notification)
		msg.Type, msg.Alarm = alarmMessageType, &resp
	}

	return msg
}

func writeEvent(ctx context.Context, conn *websocket.Conn, msg any) error {
	ctx, cancel := context.WithTimeout(ctx, eventsWriteTimeout)
	defer cancel()

	return wsjson.Write(ctx, conn, msg)
}

// writeBacklog sends msgs and returns how many it sent.
func writeBacklog(ctx context.Context, conn *websocket.Conn, msgs []any) (int, error) {
	for i, msg := range msgs {
		if err := writeEvent(ctx, conn, msg); err != nil {
			return i, err
		}
	}

	return len(msgs), nil
}

func pingClient(ctx context.Context, conn *websocket.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, eventsWriteTimeout)
	defer cancel()

	return conn.Ping(ctx)
}

// clientGone reports whether err only means the client went away.
func clientGone(err error) bool {
	return errors.Is(err, context.Canceled) || websocket.CloseStatus(err) != -1
}
