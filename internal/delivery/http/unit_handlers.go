package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/remotesync"
	"nilswitt.dev/tmd-units/internal/usecase/audit"

	"github.com/google/uuid"
)

type positionJSON struct {
	Lat    float64  `json:"lat"`
	Lon    float64  `json:"lon"`
	Height *float64 `json:"height"`
	// Accuracy is the horizontal accuracy radius in meters, null when
	// unknown.
	Accuracy *float64 `json:"accuracy"`
	// Speed is meters per second, null when unknown.
	Speed *float64 `json:"speed"`
	// Course is degrees clockwise from true north, null when unknown.
	Course *float64 `json:"course"`
	// Timestamp is when the position was measured; requests may omit it to
	// mean "now".
	Timestamp *time.Time `json:"timestamp"`
}

// unitRequest is the body of both create and update; a null or missing
// symbol or tactical name clears it. The position is set separately (see
// handleSetUnitPosition) and is rejected here.
type unitRequest struct {
	Name     string          `json:"name"`
	Position json.RawMessage `json:"position"`
	// Status is only there to be rejected, like Position.
	Status json.RawMessage `json:"status"`
	// Symbol's and TacticalName's JSON shapes are defined by their struct tags.
	Symbol       *domain.UnitSymbol   `json:"symbol"`
	TacticalName *domain.TacticalName `json:"tacticalName"`
	// Attributes replaces the unit's free attributes; null, missing or empty
	// clears them.
	Attributes []domain.UnitAttribute `json:"attributes"`
	// GroupIDs replaces the unit's groups; null or missing keeps them (on
	// create: none). Only administrators may send it.
	GroupIDs []uint `json:"groupIds"`
}

// unitPatchRequest is the body of a patch. A missing field is left
// unchanged; a null symbol, tactical name, attribute list or group list
// clears it. Symbol, tactical name, attributes and groups are replaced as a
// whole, not merged. Position is
// only there to be rejected, as in unitRequest.
type unitPatchRequest struct {
	Name         json.RawMessage `json:"name"`
	Position     json.RawMessage `json:"position"`
	Status       json.RawMessage `json:"status"`
	Symbol       json.RawMessage `json:"symbol"`
	TacticalName json.RawMessage `json:"tacticalName"`
	Attributes   json.RawMessage `json:"attributes"`
	GroupIDs     json.RawMessage `json:"groupIds"`
}

// userRefResponse names the user who created or last changed something; it is
// null once that user is deleted.
type userRefResponse struct {
	ID       uint   `json:"id"`
	Username string `json:"username"`
}

type unitResponse struct {
	ID       uuid.UUID     `json:"id"`
	Name     string        `json:"name"`
	Position *positionJSON `json:"position"`
	// Status is the FMS status; null when unknown.
	Status       *statusJSON          `json:"status"`
	Symbol       *domain.UnitSymbol   `json:"symbol"`
	TacticalName *domain.TacticalName `json:"tacticalName"`
	// Attributes are the unit's free attributes in their order; never null.
	Attributes []domain.UnitAttribute `json:"attributes"`
	CreatedAt  time.Time              `json:"createdAt"`
	UpdatedAt  time.Time              `json:"updatedAt"`
	CreatedBy  *userRefResponse       `json:"createdBy"`
	UpdatedBy  *userRefResponse       `json:"updatedBy"`
	// SyncedFrom names the instance the unit is mirrored from; null for
	// local units. Synced units can only be changed there.
	SyncedFrom *syncRemoteRefResponse `json:"syncedFrom"`
	// Groups are the groups the unit is assigned to, by name.
	Groups []groupRef `json:"groups"`
	// Requests are the unit's latest FMS 0, 5 and 9 reports, by code. They
	// leave Status alone and wait to be acknowledged.
	Requests []statusRequestJSON `json:"requests"`
}

// statusRequestJSON is a unit's latest report of a request code;
// acknowledgedAt and acknowledgedBy are null while it is pending.
type statusRequestJSON struct {
	Code           int        `json:"code"`
	Timestamp      time.Time  `json:"timestamp"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt"`
	AcknowledgedBy *string    `json:"acknowledgedBy"`
}

// statusJSON is a unit's FMS status, in responses and in
// PUT /api/units/{id}/status.
type statusJSON struct {
	// Code is the FMS status, 0 to 9. A pointer so a request without it is
	// rejected instead of read as 0.
	Code *int `json:"code"`
	// Timestamp is when the status was reported; requests may omit it to
	// mean "now".
	Timestamp *time.Time `json:"timestamp"`
}

// status converts st, stamping it with the current time unless it has a
// timestamp.
func (st *statusJSON) status() *domain.Status {
	ts := time.Now()
	if st.Timestamp != nil {
		ts = *st.Timestamp
	}

	return &domain.Status{Code: *st.Code, Timestamp: ts}
}

type syncRemoteRefResponse struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func toUnitResponse(u *domain.Unit) unitResponse {
	resp := unitResponse{
		ID:           u.ID,
		Name:         u.Name,
		Symbol:       u.Symbol,
		TacticalName: u.TacticalName,
		Attributes:   u.Attributes,
		CreatedAt:    u.CreatedAt,
		UpdatedAt:    u.UpdatedAt,
		CreatedBy:    toUserRef(u.CreatedBy),
		UpdatedBy:    toUserRef(u.UpdatedBy),
		Groups:       groupRefs(u.Groups),
		Requests:     make([]statusRequestJSON, len(u.StatusRequests)),
	}
	for i, r := range u.StatusRequests {
		resp.Requests[i] = statusRequestJSON{Code: r.Code, Timestamp: r.Timestamp, AcknowledgedAt: r.AcknowledgedAt, AcknowledgedBy: r.AcknowledgedBy}
	}

	if resp.Attributes == nil {
		resp.Attributes = []domain.UnitAttribute{}
	}

	if u.SyncRemote != nil {
		resp.SyncedFrom = &syncRemoteRefResponse{ID: u.SyncRemote.ID, Name: u.SyncRemote.Name}
	}

	if u.Status != nil && u.StatusTimestamp != nil {
		resp.Status = &statusJSON{Code: u.Status, Timestamp: u.StatusTimestamp}
	}

	if u.HasPosition() {
		resp.Position = &positionJSON{
			Lat:       *u.Latitude,
			Lon:       *u.Longitude,
			Height:    u.Height,
			Accuracy:  u.Accuracy,
			Speed:     u.Speed,
			Course:    u.Course,
			Timestamp: u.PositionTimestamp,
		}
	}

	return resp
}

// positionHistoryEntry is one entry of a unit's position history.
type positionHistoryEntry struct {
	positionJSON
	RecordedAt time.Time        `json:"recordedAt"`
	RecordedBy *userRefResponse `json:"recordedBy"`
}

func toPositionHistoryEntry(p *domain.UnitPosition) positionHistoryEntry {
	ts := p.Timestamp

	return positionHistoryEntry{
		Lat: p.Latitude, Lon: p.Longitude, Height: p.Height, Accuracy: p.Accuracy,
		Speed: p.Speed, Course: p.Course, Timestamp: &ts,
		RecordedAt: p.CreatedAt,
		RecordedBy: toUserRef(p.RecordedBy),
	}
}

func toUserRef(u *domain.User) *userRefResponse {
	if u == nil {
		return nil
	}

	return &userRefResponse{ID: u.ID, Username: u.Username}
}

func (req *unitRequest) input() domain.UnitInput {
	return domain.UnitInput{
		Name: req.Name, Symbol: req.Symbol, TacticalName: req.TacticalName,
		Attributes: req.Attributes, GroupIDs: req.GroupIDs,
	}
}

// errGroupsAdminOnly is returned when a non-administrator tries to change a
// unit's groups.
var errGroupsAdminOnly = errors.New("only administrators can assign units to groups")

// rejectGroups writes a 403 response and returns true when a unit body from
// a non-administrator contains groups.
func rejectGroups(w http.ResponseWriter, present, isAdmin bool) bool {
	if !present || isAdmin {
		return false
	}

	writeError(w, http.StatusForbidden, errGroupsAdminOnly.Error())

	return true
}

// position converts p, stamping it with the current time unless it has a
// timestamp.
func (p *positionJSON) position() *domain.Position {
	ts := time.Now()
	if p.Timestamp != nil {
		ts = *p.Timestamp
	}

	return &domain.Position{
		Latitude: p.Lat, Longitude: p.Lon, Height: p.Height, Accuracy: p.Accuracy,
		Speed: p.Speed, Course: p.Course, Timestamp: ts,
	}
}

// errPositionInUnitBody is returned for unit bodies that still carry a
// position.
var errPositionInUnitBody = errors.New("position is set via PUT /api/units/{id}/position")

// rejectPosition writes a 400 response and returns true when a unit body
// contains a position.
func rejectPosition(w http.ResponseWriter, position json.RawMessage) bool {
	if position == nil {
		return false
	}

	writeError(w, http.StatusBadRequest, errPositionInUnitBody.Error())

	return true
}

// errStatusInUnitBody is returned for unit bodies that carry a status.
var errStatusInUnitBody = errors.New("status is set via PUT /api/units/{id}/status")

// rejectStatus writes a 400 response and returns true when a unit body
// contains a status.
func rejectStatus(w http.ResponseWriter, status json.RawMessage) bool {
	if status == nil {
		return false
	}

	writeError(w, http.StatusBadRequest, errStatusInUnitBody.Error())

	return true
}

// patch returns the function applying req to a unit's current input, or an
// error when a field has the wrong type or name is null.
func (req *unitPatchRequest) patch() (func(*domain.UnitInput), error) {
	var fields unitRequest
	for _, f := range []struct {
		raw json.RawMessage
		v   any
	}{
		{req.Name, &fields.Name},
		{req.Symbol, &fields.Symbol},
		{req.TacticalName, &fields.TacticalName},
		{req.Attributes, &fields.Attributes},
		{req.GroupIDs, &fields.GroupIDs},
	} {
		if f.raw == nil {
			continue
		}

		if err := json.Unmarshal(f.raw, f.v); err != nil {
			return nil, err
		}
	}

	if string(req.Name) == "null" {
		return nil, domain.ErrInvalidName
	}

	patched := fields.input()

	return func(in *domain.UnitInput) {
		if req.Name != nil {
			in.Name = patched.Name
		}

		if req.Symbol != nil {
			in.Symbol = patched.Symbol
		}

		if req.TacticalName != nil {
			in.TacticalName = patched.TacticalName
		}

		if req.Attributes != nil {
			in.Attributes = patched.Attributes
		}

		if req.GroupIDs != nil {
			in.GroupIDs = patched.GroupIDs
		}
	}, nil
}

func (s *Server) handleListUnits(w http.ResponseWriter, r *http.Request) {
	list, err := s.units.List(r.Context())
	if err != nil {
		writeUnitError(w, err)
		return
	}

	resp := make([]unitResponse, len(list))
	for i := range list {
		resp[i] = toUnitResponse(&list[i])
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGetUnit(w http.ResponseWriter, r *http.Request) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	unit, err := s.units.Get(r.Context(), id)
	if err != nil {
		writeUnitError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, toUnitResponse(unit))
}

// parseHistoryQuery reads the optional limit, since and to parameters of the
// position history. since and to are zero when absent.
func parseHistoryQuery(q url.Values) (limit int, since, to time.Time, err error) {
	limit = domain.MaxHistoryLimit

	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > domain.MaxHistoryLimit {
			return 0, time.Time{}, time.Time{}, fmt.Errorf("limit must be between 1 and %d", domain.MaxHistoryLimit)
		}

		limit = n
	}

	if v := q.Get("since"); v != "" {
		since, err = time.Parse(time.RFC3339, v)
		if err != nil {
			return 0, time.Time{}, time.Time{}, errors.New("since must be an RFC 3339 timestamp")
		}
	}

	if v := q.Get("to"); v != "" {
		to, err = time.Parse(time.RFC3339, v)
		if err != nil {
			return 0, time.Time{}, time.Time{}, errors.New("to must be an RFC 3339 timestamp")
		}

		if !since.IsZero() && to.Before(since) {
			return 0, time.Time{}, time.Time{}, errors.New("to must not be before since")
		}
	}

	return limit, since, to, nil
}

func (s *Server) handleUnitPositions(w http.ResponseWriter, r *http.Request) {
	serveUnitHistory(w, r, s.units.History, toPositionHistoryEntry)
}

// unitPositionAtEntry is a unit's position at the time asked for.
type unitPositionAtEntry struct {
	UnitID uuid.UUID `json:"unitId"`
	positionJSON
	RecordedAt time.Time `json:"recordedAt"`
}

// parseAt reads the required at parameter of GET /api/units/positions.
func parseAt(q url.Values) (time.Time, error) {
	v := q.Get("at")
	if v == "" {
		return time.Time{}, errors.New("at is required")
	}

	at, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, errors.New("at must be an RFC 3339 timestamp")
	}

	return at, nil
}

// handleUnitPositionsAt answers where every unit was at the time at: its
// newest position measured at or before it, for a map of the past.
func (s *Server) handleUnitPositionsAt(w http.ResponseWriter, r *http.Request) {
	at, err := parseAt(r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	positions, err := s.units.PositionsAt(r.Context(), at)
	if err != nil {
		writeUnitError(w, err)
		return
	}

	resp := make([]unitPositionAtEntry, len(positions))
	for i := range positions {
		p := &positions[i]
		ts := p.Timestamp
		resp[i] = unitPositionAtEntry{
			UnitID: p.UnitID,
			Lat:    p.Latitude, Lon: p.Longitude, Height: p.Height, Accuracy: p.Accuracy,
			Speed: p.Speed, Course: p.Course, Timestamp: &ts,
			RecordedAt: p.CreatedAt,
		}
	}

	writeJSON(w, http.StatusOK, resp)
}

// serveUnitHistory answers with the entries list returns for the unit in the
// path, filtered by the limit, since and to query parameters, each converted
// for the response.
func serveUnitHistory[E, R any](
	w http.ResponseWriter, r *http.Request,
	list func(ctx context.Context, id uuid.UUID, limit int, since, to time.Time) ([]E, error),
	convert func(*E) R,
) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	limit, since, to, err := parseHistoryQuery(r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	entries, err := list(r.Context(), id, limit, since, to)
	if err != nil {
		writeUnitError(w, err)
		return
	}

	resp := make([]R, len(entries))
	for i := range entries {
		resp[i] = convert(&entries[i])
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCreateUnit(w http.ResponseWriter, r *http.Request) {
	var req unitRequest
	if !decodeJSON(w, r, &req) || rejectPosition(w, req.Position) || rejectStatus(w, req.Status) || rejectGroups(w, req.GroupIDs != nil, auth.UserFromContext(r.Context()).IsAdmin) {
		return
	}

	current := auth.UserFromContext(r.Context())

	unit, err := s.units.Create(r.Context(), req.input(), current)
	if err != nil {
		writeUnitError(w, err)
		return
	}

	slog.Info("unit created", "by", current.Username, "unit", unit.Name, "id", unit.ID)
	s.record(r, audit.Entry{Action: audit.ActionUnitCreate, TargetType: audit.TargetUnit, TargetID: unit.ID.String(), TargetName: unit.Name})
	writeJSON(w, http.StatusCreated, toUnitResponse(unit))
}

func (s *Server) handleUpdateUnit(w http.ResponseWriter, r *http.Request) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	var req unitRequest
	if !decodeJSON(w, r, &req) || rejectPosition(w, req.Position) || rejectStatus(w, req.Status) || rejectGroups(w, req.GroupIDs != nil, auth.UserFromContext(r.Context()).IsAdmin) {
		return
	}

	current := auth.UserFromContext(r.Context())

	unit, changed, err := s.units.Update(r.Context(), id, req.input(), current)
	if err != nil {
		writeUnitError(w, err)
		return
	}

	slog.Info("unit updated", "by", current.Username, "unit", unit.Name, "id", unit.ID)
	s.recordUnitUpdate(r, unit, changed)
	writeJSON(w, http.StatusOK, toUnitResponse(unit))
}

func (s *Server) handlePatchUnit(w http.ResponseWriter, r *http.Request) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	var req unitPatchRequest
	if !decodeJSON(w, r, &req) || rejectPosition(w, req.Position) || rejectStatus(w, req.Status) || rejectGroups(w, req.GroupIDs != nil, auth.UserFromContext(r.Context()).IsAdmin) {
		return
	}

	patch, err := req.patch()
	if errors.Is(err, domain.ErrInvalidName) {
		writeUnitError(w, err)
		return
	}

	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	current := auth.UserFromContext(r.Context())

	unit, changed, err := s.units.Patch(r.Context(), id, patch, current)
	if err != nil {
		writeUnitError(w, err)
		return
	}

	slog.Info("unit patched", "by", current.Username, "unit", unit.Name, "id", unit.ID)
	s.recordUnitUpdate(r, unit, changed)
	writeJSON(w, http.StatusOK, toUnitResponse(unit))
}

// handleSetUnitPosition sets the unit's position. Like every position change
// it is recorded in the position history, not the audit log.
func (s *Server) handleSetUnitPosition(w http.ResponseWriter, r *http.Request) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	var req positionJSON
	if !decodeJSON(w, r, &req) {
		return
	}

	s.setUnitPosition(w, r, id, req.position())
}

func (s *Server) handleClearUnitPosition(w http.ResponseWriter, r *http.Request) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	s.setUnitPosition(w, r, id, nil)
}

// setUnitPosition sets the unit's position, or clears it when p is nil, and
// responds with the unit.
func (s *Server) setUnitPosition(w http.ResponseWriter, r *http.Request, id uuid.UUID, p *domain.Position) {
	current := auth.UserFromContext(r.Context())

	unit, err := s.units.SetPosition(r.Context(), id, p, current)
	if err != nil {
		writeUnitError(w, err)
		return
	}

	slog.Debug("unit position set", "by", current.Username, "id", id, "cleared", p == nil)
	writeJSON(w, http.StatusOK, toUnitResponse(unit))
}

// handleSetUnitStatus sets the unit's FMS status. Status reports are as
// frequent as positions, so they aren't recorded in the audit log either.
func (s *Server) handleSetUnitStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	var req statusJSON
	if !decodeJSON(w, r, &req) {
		return
	}

	if req.Code == nil {
		writeUnitError(w, domain.ErrInvalidStatus)
		return
	}

	s.setUnitStatus(w, r, id, req.status())
}

func (s *Server) handleClearUnitStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	s.setUnitStatus(w, r, id, nil)
}

// setUnitStatus sets the unit's status, or clears it when st is nil, and
// responds with the unit.
func (s *Server) setUnitStatus(w http.ResponseWriter, r *http.Request, id uuid.UUID, st *domain.Status) {
	current := auth.UserFromContext(r.Context())

	unit, err := s.units.SetStatus(r.Context(), id, st, current)
	if err != nil {
		writeUnitError(w, err)
		return
	}

	slog.Debug("unit status set", "by", current.Username, "id", id, "cleared", st == nil)
	writeJSON(w, http.StatusOK, toUnitResponse(unit))
}

// handleAcknowledgeStatusRequest acknowledges the unit's request of the code
// in the path. A unit mirrored from another instance is acknowledged there
// (202 Accepted with the unit as it is here): the change arrives through
// sync.
func (s *Server) handleAcknowledgeStatusRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	code, err := strconv.Atoi(r.PathValue("code"))
	if err != nil || !domain.IsRequestCode(code) {
		writeUnitError(w, domain.ErrRequestNotFound)
		return
	}

	current := auth.UserFromContext(r.Context())

	unit, err := s.units.AcknowledgeRequest(r.Context(), id, code, current)
	if errors.Is(err, domain.ErrUnitSynced) {
		s.acknowledgeRemoteRequest(w, r, id, code)
		return
	}

	if err != nil {
		writeUnitError(w, err)
		return
	}

	slog.Info("unit status request acknowledged", "by", current.Username, "unit", unit.Name, "code", code)
	s.record(r, audit.Entry{
		Action: audit.ActionUnitRequestAck, TargetType: audit.TargetUnit, TargetID: unit.ID.String(), TargetName: unit.Name,
		Details: map[string]any{"code": code},
	})
	writeJSON(w, http.StatusOK, toUnitResponse(unit))
}

// acknowledgeRemoteRequest forwards the acknowledgement of a mirrored unit's
// request to the instance it is mirrored from, which records it under the
// user this server syncs as.
func (s *Server) acknowledgeRemoteRequest(w http.ResponseWriter, r *http.Request, id uuid.UUID, code int) {
	unit, err := s.units.Get(r.Context(), id)
	if err != nil {
		writeUnitError(w, err)
		return
	}

	if unit.SyncRemoteID == nil || s.sync == nil {
		writeUnitError(w, domain.ErrUnitSynced)
		return
	}

	err = s.sync.AcknowledgeRequest(r.Context(), *unit.SyncRemoteID, id, code)

	var statusErr *remotesync.StatusError
	switch {
	case errors.As(err, &statusErr) && statusErr.Status == http.StatusNotFound:
		writeUnitError(w, domain.ErrRequestNotFound)
		return
	case err != nil:
		slog.Warn("forward status request acknowledgement", "unit", id, "remote", *unit.SyncRemoteID, "err", err)
		writeError(w, http.StatusBadGateway, "the instance the unit is synced from could not acknowledge it: "+err.Error())

		return
	}

	current := auth.UserFromContext(r.Context())
	slog.Info("unit status request acknowledged at its remote", "by", current.Username, "unit", unit.Name, "code", code)
	s.record(r, audit.Entry{
		Action: audit.ActionUnitRequestAck, TargetType: audit.TargetUnit, TargetID: unit.ID.String(), TargetName: unit.Name,
		Details: map[string]any{"code": code, "remote": unit.SyncRemoteID.String()},
	})
	writeJSON(w, http.StatusAccepted, toUnitResponse(unit))
}

func (s *Server) handleDeleteUnit(w http.ResponseWriter, r *http.Request) {
	id, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	unit, err := s.units.Delete(r.Context(), id)
	if err != nil {
		writeUnitError(w, err)
		return
	}

	slog.Info("unit deleted", "by", auth.UserFromContext(r.Context()).Username, "id", id)
	s.record(r, audit.Entry{Action: audit.ActionUnitDelete, TargetType: audit.TargetUnit, TargetID: id.String(), TargetName: unit.Name})
	w.WriteHeader(http.StatusNoContent)
}

// recordUnitUpdate adds an update of unit that changed the given fields to
// the audit log, unless nothing changed. Position changes never get here: the
// position history records them.
func (s *Server) recordUnitUpdate(r *http.Request, unit *domain.Unit, changed []domain.Field) {
	if len(changed) == 0 {
		return
	}

	s.record(r, audit.Entry{
		Action: audit.ActionUnitUpdate, TargetType: audit.TargetUnit, TargetID: unit.ID.String(), TargetName: unit.Name,
		Details: map[string]any{"changed": changed},
	})
}

func unitIDFromPath(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, domain.ErrUnitNotFound.Error())
		return uuid.Nil, false
	}

	return id, true
}

// writeUnitError maps unit errors to responses; anything unexpected is
// logged and reported as a generic 500.
func writeUnitError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrUnitNotFound), errors.Is(err, domain.ErrRequestNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrNameTaken), errors.Is(err, domain.ErrUnitSynced):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, domain.ErrInvalidName), errors.Is(err, domain.ErrInvalidPosition),
		errors.Is(err, domain.ErrInvalidSymbol), errors.Is(err, domain.ErrInvalidTacticalName), errors.Is(err, domain.ErrInvalidAttributes),
		errors.Is(err, domain.ErrGroupNotFound), errors.Is(err, domain.ErrInvalidStatus),
		errors.Is(err, domain.ErrInvalidRequest), errors.Is(err, domain.ErrInvalidCSV), errors.Is(err, domain.ErrInvalidNotification):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		slog.Error("unit management", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
