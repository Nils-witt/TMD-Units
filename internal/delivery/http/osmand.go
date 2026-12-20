package http

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"nilswitt.dev/tmd-units/internal/domain"
)

// osmandPath takes the reports of tracking apps speaking the OsmAnd
// protocol (https://www.traccar.org/osmand/), as query or form parameters
// of a GET or POST. The device ID is a unit's tracking key.
const osmandPath = "/api/osmand"

// maxOsmAndBody bounds a POSTed report; a real one is well under 1 KiB.
const maxOsmAndBody = 64 << 10

// The limits on reports. A client guessing keys gets ten tries and then one
// every six seconds; a key may send a minute's backlog at once and two
// reports a second after that, which no app's interval comes near, but
// which lets one that was offline catch up.
const (
	failedKeyBurst = 10
	failedKeyRate  = 1.0 / 6
	keyBurst       = 60
	keyRate        = 2
)

// osmandLimits rate-limits the reports: unknown keys per client IP, and
// reports per key.
type osmandLimits struct {
	failures *rateLimiter
	keys     *rateLimiter
}

func newOsmAndLimits() *osmandLimits {
	return &osmandLimits{
		failures: newRateLimiter(failedKeyRate, failedKeyBurst),
		keys:     newRateLimiter(keyRate, keyBurst),
	}
}

// handleOsmAnd takes a report: 200 with an empty body when it was stored
// (or, for valid=false, only its attributes), 400 when it can't be read, 404
// for an unknown key, 409 for a unit mirrored from another instance and 429
// when the client or key sends too much. The apps only look at the status.
func (s *Server) handleOsmAnd(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxOsmAndBody)
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}

	client := clientAddr(r)
	if s.osmand.failures.exhausted(client) {
		writeError(w, http.StatusTooManyRequests, "too many unknown keys")
		return
	}

	report, parseErr := domain.ParseOsmAndReport(r.Form, time.Now())
	if report.DeviceID == "" {
		writeError(w, http.StatusBadRequest, parseErr.Error())
		return
	}

	key, err := s.tracking.Authenticate(r.Context(), report.DeviceID)
	if errors.Is(err, domain.ErrTrackingKeyNotFound) {
		s.osmand.failures.allow(client)
		writeError(w, http.StatusNotFound, err.Error())

		return
	}

	if err != nil {
		slog.Error("osmand report", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")

		return
	}

	if !s.osmand.keys.allow(key.ID.String()) {
		writeError(w, http.StatusTooManyRequests, "too many reports")
		return
	}

	if parseErr != nil {
		slog.Debug("osmand report refused", "key", key.ID, "unit", key.UnitID, "err", parseErr)
		writeError(w, http.StatusBadRequest, parseErr.Error())

		return
	}

	if err := s.tracking.Report(r.Context(), key, report); err != nil {
		writeOsmAndError(w, key.UnitID.String(), err)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func writeOsmAndError(w http.ResponseWriter, unitID string, err error) {
	switch {
	case errors.Is(err, domain.ErrUnitNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrUnitSynced):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, domain.ErrInvalidPosition), errors.Is(err, domain.ErrInvalidAttributes):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		slog.Error("osmand report", "unit", unitID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

// clientAddr is the client's IP address (realIP has replaced a trusted
// proxy's with it), or the remote address as it is when it isn't one.
func clientAddr(r *http.Request) string {
	if addr, ok := parseIP(r.RemoteAddr); ok {
		return addr.String()
	}

	return r.RemoteAddr
}
