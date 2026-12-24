package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-units/internal/domain"

	"github.com/google/uuid"
)

func TestCreateUnitAlarmRequiresFields(t *testing.T) {
	t.Parallel()

	s := &Server{}

	for _, body := range []string{
		`{"lon":7,"title":"x"}`,
		`{"lat":50,"title":"x"}`,
		`{"lat":50,"lon":7}`,
		`not json`,
	} {
		id := uuid.NewString()
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/units/"+id+"/alarms", strings.NewReader(body))
		r.SetPathValue("id", id)

		w := httptest.NewRecorder()
		s.handleCreateUnitAlarm(w, r)

		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", body, w.Code)
		}
	}
}

func TestAlarmResponse(t *testing.T) {
	t.Parallel()

	ref := "E-1"
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a := &domain.UnitNotification{ID: uuid.New(), UnitID: uuid.New(), Latitude: new(50.0), Longitude: new(7.0), Title: new("Brand"), ReferenceID: &ref, Timestamp: ts, CreatedBy: &domain.User{ID: 1, Username: "disp"}}

	resp := toAlarmResponse(a)
	if resp.Lat != 50 || resp.Lon != 7 || resp.Title != "Brand" || *resp.ReferenceID != ref || resp.Address != nil || resp.CreatedBy.Username != "disp" || resp.UpdatedBy != nil || !resp.Timestamp.Equal(ts) {
		t.Errorf("got %+v", resp)
	}
}
