package http

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"

	"github.com/google/uuid"
)

// TestUnitNotificationRoutes sends and lists notifications over HTTP, on the
// routes for every kind and on the deprecated ones, whose JSON other systems
// rely on. It needs a scratch PostgreSQL database in TEST_DATABASE_URL.
func TestUnitNotificationRoutes(t *testing.T) {
	t.Parallel()

	const alarmsPath, notificationsPath = "/alarms", "/notifications"

	s, srv, db := newDBServer(t)
	user := postgrestest.CreateUser(t, db, "notify-"+rand.Text()[:8])
	token := issueToken(t, s, "service:"+strings.ToLower(rand.Text()[:8]))

	unit, err := s.units.Create(t.Context(), domain.UnitInput{Name: rand.Text()[:8] + "-http"}, user)
	if err != nil {
		t.Fatal(err)
	}

	do := func(method, path, body string) (int, []byte) {
		t.Helper()

		req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/units/"+unit.ID.String()+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}

		req.Header.Set("Authorization", "Bearer "+token)

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()

		answer, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}

		return resp.StatusCode, answer
	}

	for _, tc := range []struct {
		name string
		path string
		body string
		want int
	}{
		{"alarm without lat", alarmsPath, `{"lon":7,"title":"x"}`, http.StatusBadRequest},
		{"alarm without lon", alarmsPath, `{"lat":50,"title":"x"}`, http.StatusBadRequest},
		{"alarm without title", alarmsPath, `{"lat":50,"lon":7}`, http.StatusBadRequest},
		{"no json", alarmsPath, `not json`, http.StatusBadRequest},
		{"alarm", alarmsPath, `{"lat":50,"lon":7,"title":"Brand","referenceId":"E-1"}`, http.StatusCreated},
		{"same alarm on the new route", notificationsPath, `{"kind":"alarm","lat":50,"lon":7,"title":"Brand","referenceId":"E-1"}`, http.StatusOK},
		{"no kind", notificationsPath, `{"lat":50,"lon":7,"title":"Brand"}`, http.StatusBadRequest},
		{"update of nothing", notificationsPath, `{"kind":"mission_update","title":"Brand 3","referenceId":"E-1"}`, http.StatusBadRequest},
		{"update", notificationsPath, `{"kind":"mission_update","title":"Brand 3","referenceId":"E-1","changed":["type"]}`, http.StatusCreated},
		{"abort", notificationsPath, `{"kind":"mission_abort","referenceId":"E-1"}`, http.StatusCreated},
		{"abort again", notificationsPath, `{"kind":"mission_abort","referenceId":"E-1","details":"Fehlalarm"}`, http.StatusOK},
	} {
		if status, answer := do(http.MethodPost, tc.path, tc.body); status != tc.want {
			t.Fatalf("%s: status = %d (%s), want %d", tc.name, status, answer, tc.want)
		}
	}

	list := func(path string) []map[string]any {
		t.Helper()

		status, answer := do(http.MethodGet, path, "")

		var out []map[string]any
		if err := json.Unmarshal(answer, &out); err != nil || status != http.StatusOK {
			t.Fatalf("list %s: status = %d, err = %v", path, status, err)
		}

		return out
	}

	alarms := list(alarmsPath)
	if len(alarms) != 1 || alarms[0]["title"] != "Brand" || alarms[0]["kind"] != nil {
		t.Errorf("alarms = %v, want the alarm only, without a kind", alarms)
	}

	if all := list(notificationsPath); len(all) != 3 {
		t.Errorf("got %d notifications, want 3", len(all))
	}

	aborts := list(notificationsPath + "?kind=mission_abort")
	if len(aborts) != 1 || aborts[0]["details"] != "Fehlalarm" || aborts[0]["lat"] != nil {
		t.Errorf("aborts = %v, want the resent one", aborts)
	}

	if changed, ok := aborts[0]["changed"].([]any); !ok || len(changed) != 0 {
		t.Errorf("changed = %v, want an empty list", aborts[0]["changed"])
	}

	if status, _ := do(http.MethodGet, notificationsPath+"?kind=weather", ""); status != http.StatusBadRequest {
		t.Errorf("unknown kind: status = %d, want 400", status)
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
