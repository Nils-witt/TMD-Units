package http

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
)

type createTrackingKeyRequest struct {
	Label string `json:"label"`
}

type trackingKeyResponse struct {
	ID         uuid.UUID  `json:"id"`
	UnitID     uuid.UUID  `json:"unitId"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	// CreatedBy is the creator's username, whom reports act as; nil once
	// that user is deleted.
	CreatedBy *string `json:"createdBy"`
	// Key is the secret key, only in the answer that creates it.
	Key string `json:"key,omitempty"`
}

func toTrackingKeyResponse(k *domain.TrackingKey) trackingKeyResponse {
	resp := trackingKeyResponse{ID: k.ID, UnitID: k.UnitID, Label: k.Label, CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt}
	if k.CreatedBy != nil {
		resp.CreatedBy = &k.CreatedBy.Username
	}

	return resp
}

func (s *Server) handleListTrackingKeys(w http.ResponseWriter, r *http.Request) {
	unitID, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	keys, err := s.tracking.List(r.Context(), unitID)
	if err != nil {
		writeTrackingKeyError(w, err)
		return
	}

	resp := make([]trackingKeyResponse, len(keys))
	for i := range keys {
		resp[i] = toTrackingKeyResponse(&keys[i])
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCreateTrackingKey(w http.ResponseWriter, r *http.Request) {
	unitID, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	var req createTrackingKeyRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	user := auth.UserFromContext(r.Context())

	key, secret, err := s.tracking.Create(r.Context(), unitID, req.Label, user)
	if err != nil {
		writeTrackingKeyError(w, err)
		return
	}

	slog.Info("tracking key created", "by", user.Username, "unit", unitID, "key", key.ID)
	s.record(r, audit.Entry{
		Action: audit.ActionTrackingKeyCreate, TargetType: audit.TargetTrackingKey, TargetID: key.ID.String(), TargetName: key.Label,
		Details: s.trackingKeyDetails(r, unitID),
	})

	resp := toTrackingKeyResponse(key)
	resp.Key = secret
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleDeleteTrackingKey(w http.ResponseWriter, r *http.Request) {
	unitID, ok := unitIDFromPath(w, r)
	if !ok {
		return
	}

	keyID, err := uuid.Parse(r.PathValue("keyId"))
	if err != nil {
		writeTrackingKeyError(w, domain.ErrTrackingKeyNotFound)
		return
	}

	key, err := s.tracking.Delete(r.Context(), unitID, keyID)
	if err != nil {
		writeTrackingKeyError(w, err)
		return
	}

	slog.Info("tracking key deleted", "by", auth.UserFromContext(r.Context()).Username, "unit", unitID, "key", key.ID)
	s.record(r, audit.Entry{
		Action: audit.ActionTrackingKeyDelete, TargetType: audit.TargetTrackingKey, TargetID: key.ID.String(), TargetName: key.Label,
		Details: s.trackingKeyDetails(r, unitID),
	})
	w.WriteHeader(http.StatusNoContent)
}

// trackingKeyDetails names the key's unit in the audit log.
func (s *Server) trackingKeyDetails(r *http.Request, unitID uuid.UUID) map[string]any {
	details := map[string]any{"unitId": unitID.String()}
	if unit, err := s.units.Get(r.Context(), unitID); err == nil {
		details["unitName"] = unit.Name
	}

	return details
}

func writeTrackingKeyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrTrackingKeyNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrInvalidTrackingKey):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeUnitError(w, err)
	}
}
