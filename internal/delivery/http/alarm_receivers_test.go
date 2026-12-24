package http

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"

	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/health"
	"nilswitt.dev/tmd-kit/tokens/apitoken"

	"nilswitt.dev/tmd-units/internal/config"
	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
	"nilswitt.dev/tmd-units/internal/usecase/settings"
	"nilswitt.dev/tmd-units/internal/usecase/units"
)

func TestParseAlarmsSince(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)

	for name, tc := range map[string]struct {
		raw     string
		want    time.Time
		wantErr bool
	}{
		"none":     {raw: ""},
		"recent":   {raw: "2026-01-02T11:00:00Z", want: now.Add(-time.Hour - alarmReplayOverlap)},
		"too old":  {raw: "2025-01-02T11:00:00Z", want: now.Add(-maxAlarmReplay)},
		"no time":  {raw: "yesterday", wantErr: true},
		"no zone":  {raw: "2026-01-02T11:00:00", wantErr: true},
		"unix sec": {raw: "1767351600", wantErr: true},
	} {
		got, err := parseAlarmsSince(tc.raw, now)
		if (err != nil) != tc.wantErr || !got.Equal(tc.want) {
			t.Errorf("%s: got %v, %v; want %v, error %t", name, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestAlarmStreamMessages(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	missed := testAlarm()
	missed.UpdatedAt = at
	updated := missed
	updated.UpdatedAt = at.Add(time.Second)
	fresh := testAlarm()
	abort := domain.UnitNotification{ID: uuid.New(), Kind: domain.NotificationMissionAbort}

	stream := newAlarmStream([]domain.UnitNotification{missed})
	if len(stream.backlog) != 1 {
		t.Fatalf("backlog = %v, want the missed alarm", stream.backlog)
	}

	for name, tc := range map[string]struct {
		ev   domain.Event
		want bool
	}{
		"unit change":      {domain.Event{Type: domain.EventUpdated, Unit: &domain.Unit{}}, false},
		"replayed already": {domain.Event{Type: domain.EventNotification, Notification: &missed}, false},
		"updated since":    {domain.Event{Type: domain.EventNotification, Notification: &updated}, true},
		"new":              {domain.Event{Type: domain.EventNotification, Notification: &fresh}, true},
		"another kind":     {domain.Event{Type: domain.EventNotification, Notification: &abort}, false},
	} {
		if _, ok := stream.message(tc.ev); ok != tc.want {
			t.Errorf("%s: sent = %t, want %t", name, ok, tc.want)
		}
	}
}

func testAlarm() domain.UnitNotification {
	return domain.UnitNotification{
		ID: uuid.New(), UnitID: uuid.New(), Kind: domain.NotificationAlarm,
		Latitude: new(50.0), Longitude: new(7.0), Title: new("Brand"),
	}
}

// TestAlarmReceiver follows the alarm stream with an alarm receiver's token,
// and tries it on the rest of the API. It needs a scratch PostgreSQL
// database in TEST_DATABASE_URL.
func TestAlarmReceiver(t *testing.T) {
	t.Parallel()

	db := postgrestest.Open(t)
	apiTokens := apitoken.New(db, accounts.TokenService, nil)
	s := New(&config.Config{}, Deps{
		Auth: accounts.NewService(db, apiTokens), APITokens: apiTokens,
		Units: units.NewService(postgres.NewUnitStore(db)), Settings: &settings.Service{},
		Audit: audit.NewService(postgres.NewAuditStore(db)),
	})

	srv := httptest.NewServer(s.Handler(fstest.MapFS{}, health.NewReadiness("i1"), health.NewStatus(buildinfo.Get(), "i1")))
	defer srv.Close()

	name := strings.ToLower(rand.Text()[:8])

	issue := func(owner string) string {
		t.Helper()

		_, secret, err := apiTokens.Issue(t.Context(), apitoken.Spec{Owner: owner, Name: "t", CreatedBy: "test"})
		if err != nil {
			t.Fatal(err)
		}

		return secret
	}

	admin := postgrestest.CreateUser(t, db, name+"-admin")
	if _, err := db.Exec(t.Context(), `UPDATE users SET is_admin = true, oidc_issuer = 'https://idp.example', oidc_subject = $2 WHERE id = $1`,
		admin.ID, admin.Username); err != nil {
		t.Fatal(err)
	}

	adminToken := issue(admin.Username)

	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"name":"Not Valid"}`, http.StatusBadRequest},
		{`{"name":"r` + name + `"}`, http.StatusCreated},
		{`{"name":"r` + name + `"}`, http.StatusConflict},
	} {
		if got := requestStatus(t, http.MethodPost, srv.URL+"/api/alarm-receivers", adminToken, tc.body); got != tc.want {
			t.Fatalf("create %s = %d, want %d", tc.body, got, tc.want)
		}
	}

	secret := issue("service:r" + name)

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, unitsPath},
		{http.MethodPost, unitsPath},
		{http.MethodGet, "/api/units/events"},
		{http.MethodGet, "/api/settings"},
		{http.MethodGet, "/api/auth/me"},
		{http.MethodGet, "/api/users"},
		{http.MethodGet, "/api/tokens"},
	} {
		if got := requestStatus(t, tc.method, srv.URL+tc.path, secret, ""); got != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", tc.method, tc.path, got)
		}
	}

	if got := requestStatus(t, http.MethodGet, srv.URL+alarmEventsPath+"?since=yesterday", secret, ""); got != http.StatusBadRequest {
		t.Errorf("malformed since = %d, want 400", got)
	}

	dispatcher := postgrestest.CreateUser(t, db, name+"-dispatch")

	unit, err := s.units.Create(t.Context(), domain.UnitInput{Name: name}, dispatcher)
	if err != nil {
		t.Fatal(err)
	}

	alarm := func(title string) {
		t.Helper()

		if _, _, err := s.units.Notify(t.Context(), unit.ID, domain.NotificationInput{
			Kind: domain.NotificationAlarm, Latitude: new(50.0), Longitude: new(7.0), Title: &title,
		}, dispatcher); err != nil {
			t.Fatal(err)
		}
	}

	alarm("missed")

	since := time.Now().UTC().Format(time.RFC3339)

	conn, _, err := websocket.Dial(t.Context(), srv.URL+alarmEventsPath+"?since="+since, &websocket.DialOptions{ //nolint:bodyclose // websocket.Dial handles the response body
		HTTPHeader: http.Header{"Authorization": {"Bearer " + secret}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.CloseNow() }()

	expectAlarm(t, conn, unit, "missed")
	alarm("live")
	expectAlarm(t, conn, unit, "live")
}

func requestStatus(t *testing.T, method, url, token, body string) int {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	_ = resp.Body.Close()

	return resp.StatusCode
}

// expectAlarm reads until the next alarm of unit: tests running in parallel
// share the database, so the replay can hold their alarms too.
func expectAlarm(t *testing.T, conn *websocket.Conn, unit *domain.Unit, title string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	for {
		var msg alarmEventMessage
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			t.Fatalf("waiting for alarm %q: %v", title, err)
		}

		if msg.Unit.ID != unit.ID {
			continue
		}

		if msg.Type != alarmMessageType || msg.Unit.Name != unit.Name || msg.Alarm.Title != title {
			t.Errorf("message = %+v, want alarm %q of %s", msg, title, unit.Name)
		}

		return
	}
}
