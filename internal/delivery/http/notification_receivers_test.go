package http

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/health"
	"nilswitt.dev/tmd-kit/tokens/apitoken"

	"nilswitt.dev/tmd-units/internal/config"
	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/infrastructure/accounts"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
	"nilswitt.dev/tmd-units/internal/usecase/settings"
	"nilswitt.dev/tmd-units/internal/usecase/units"
)

func TestParseNotificationsSince(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)

	for name, tc := range map[string]struct {
		raw     string
		want    time.Time
		wantErr bool
	}{
		"none":     {raw: ""},
		"recent":   {raw: "2026-01-02T11:00:00Z", want: now.Add(-time.Hour - notificationReplayOverlap)},
		"too old":  {raw: "2025-01-02T11:00:00Z", want: now.Add(-maxNotificationReplay)},
		"no time":  {raw: "yesterday", wantErr: true},
		"no zone":  {raw: "2026-01-02T11:00:00", wantErr: true},
		"unix sec": {raw: "1767351600", wantErr: true},
	} {
		got, err := parseNotificationsSince(tc.raw, now)
		if (err != nil) != tc.wantErr || !got.Equal(tc.want) {
			t.Errorf("%s: got %v, %v; want %v, error %t", name, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestParseNotificationKinds(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		raw     string
		want    []domain.NotificationKind
		wantErr bool
	}{
		"none":        {raw: ""},
		"one":         {raw: "alarm", want: []domain.NotificationKind{domain.NotificationAlarm}},
		"two":         {raw: "alarm, mission_abort", want: []domain.NotificationKind{domain.NotificationAlarm, domain.NotificationMissionAbort}},
		"unknown":     {raw: "alarm,weather", wantErr: true},
		"empty entry": {raw: "alarm,", wantErr: true},
	} {
		got, err := parseNotificationKinds(tc.raw)
		if (err != nil) != tc.wantErr || !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, %v; want %v, error %t", name, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestNotificationStreamMessages(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	missed := testAlarm()
	missed.UpdatedAt = at
	updated := missed
	updated.UpdatedAt = at.Add(time.Second)
	fresh := testAlarm()
	abort := domain.UnitNotification{ID: uuid.New(), Kind: domain.NotificationMissionAbort}

	stream := newNotificationStream([]domain.UnitNotification{missed}, []domain.NotificationKind{domain.NotificationAlarm})
	if len(stream.backlog) != 1 {
		t.Fatalf("backlog = %v, want the missed one", stream.backlog)
	}

	for name, tc := range map[string]struct {
		ev   domain.Event
		want bool
	}{
		"unit change":      {domain.Event{Type: domain.EventUpdated, Unit: &domain.Unit{}}, false},
		"replayed already": {domain.Event{Type: domain.EventNotification, Notification: &missed}, false},
		"updated since":    {domain.Event{Type: domain.EventNotification, Notification: &updated}, true},
		"new":              {domain.Event{Type: domain.EventNotification, Notification: &fresh}, true},
		"kind left out":    {domain.Event{Type: domain.EventNotification, Notification: &abort}, false},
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

// TestNotificationReceiver follows the stream with a notification receiver's token,
// and tries it on the rest of the API. It needs a scratch PostgreSQL
// database in TEST_DATABASE_URL.
func TestNotificationReceiver(t *testing.T) {
	t.Parallel()

	s, srv, db := newDBServer(t)

	name := strings.ToLower(rand.Text()[:8])

	admin := postgrestest.CreateUser(t, db, name+"-admin")
	if _, err := db.Exec(t.Context(), `UPDATE users SET is_admin = true, oidc_issuer = 'https://idp.example', oidc_subject = $2 WHERE id = $1`,
		admin.ID, admin.Username); err != nil {
		t.Fatal(err)
	}

	adminToken := issueToken(t, s, admin.Username)

	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"name":"Not Valid"}`, http.StatusBadRequest},
		{`{"name":"r` + name + `"}`, http.StatusCreated},
		{`{"name":"r` + name + `"}`, http.StatusConflict},
	} {
		if got := requestStatus(t, http.MethodPost, srv.URL+"/api/notification-receivers", adminToken, tc.body); got != tc.want {
			t.Fatalf("create %s = %d, want %d", tc.body, got, tc.want)
		}
	}

	secret := issueToken(t, s, "service:r"+name)

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, unitsPath},
		{http.MethodPost, unitsPath},
		{http.MethodGet, "/api/units/events"},
		{http.MethodGet, "/api/settings"},
		{http.MethodGet, mePath},
		{http.MethodGet, usersPath},
		{http.MethodGet, tokensPath},
	} {
		if got := requestStatus(t, tc.method, srv.URL+tc.path, secret, ""); got != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", tc.method, tc.path, got)
		}
	}

	if got := requestStatus(t, http.MethodGet, srv.URL+notificationEventsPath+"?since=yesterday", secret, ""); got != http.StatusBadRequest {
		t.Errorf("malformed since = %d, want 400", got)
	}

	if got := requestStatus(t, http.MethodGet, srv.URL+notificationEventsPath+"?kinds=weather", secret, ""); got != http.StatusBadRequest {
		t.Errorf("unknown kind = %d, want 400", got)
	}

	dispatcher := postgrestest.CreateUser(t, db, name+"-dispatch")

	unit, err := s.units.Create(t.Context(), domain.UnitInput{Name: name}, dispatcher)
	if err != nil {
		t.Fatal(err)
	}

	notify := func(in domain.NotificationInput) {
		t.Helper()

		if _, _, err := s.units.Notify(t.Context(), unit.ID, in, dispatcher); err != nil {
			t.Fatal(err)
		}
	}

	ref := "E-" + name
	alarm := domain.NotificationInput{
		Kind: domain.NotificationAlarm, Latitude: new(50.0), Longitude: new(7.0), Title: new("Brand"), ReferenceID: &ref,
	}
	update := domain.NotificationInput{
		Kind: domain.NotificationMissionUpdate, Title: new("Brand 3"), ReferenceID: &ref,
		Changed: []domain.NotificationField{domain.NotificationFieldType},
	}
	abort := domain.NotificationInput{Kind: domain.NotificationMissionAbort, ReferenceID: &ref}

	notify(alarm)

	since := time.Now().UTC().Format(time.RFC3339)
	all := dialNotifications(t, srv.URL+notificationEventsPath+"?since="+since, secret)
	aborts := dialNotifications(t, srv.URL+notificationEventsPath+"?kinds=mission_abort&since="+since, secret)

	expectNotification(t, all, unit, domain.NotificationAlarm)
	notify(update)
	expectNotification(t, all, unit, domain.NotificationMissionUpdate)
	notify(abort)
	expectNotification(t, all, unit, domain.NotificationMissionAbort)
	// Neither the replayed alarm nor the live update came before it.
	expectNotification(t, aborts, unit, domain.NotificationMissionAbort)
}

func dialNotifications(t *testing.T, url, token string) *websocket.Conn {
	t.Helper()

	conn, _, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{ //nolint:bodyclose // websocket.Dial handles the response body
		HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	t.Cleanup(func() { _ = conn.CloseNow() })

	return conn
}

// newDBServer serves the API on the database in TEST_DATABASE_URL.
func newDBServer(t *testing.T) (*Server, *httptest.Server, *pgxpool.Pool) {
	t.Helper()

	return newDBServerWith(t, auth.Certificates{})
}

func newDBServerWith(t *testing.T, certificates auth.Certificates) (*Server, *httptest.Server, *pgxpool.Pool) {
	t.Helper()

	db := postgrestest.Open(t)
	apiTokens := apitoken.New(db, accounts.TokenService, nil)
	s := New(&config.Config{}, Deps{
		Auth: accounts.NewService(db, apiTokens), Certificates: certificates, APITokens: apiTokens,
		Units: units.NewService(postgres.NewUnitStore(db)), Settings: &settings.Service{},
		Audit: audit.NewService(postgres.NewAuditStore(db)),
	})

	srv := httptest.NewServer(s.Handler(fstest.MapFS{}, health.NewReadiness("i1"), health.NewStatus(buildinfo.Get(), "i1")))
	t.Cleanup(srv.Close)

	return s, srv, db
}

func issueToken(t *testing.T, s *Server, owner string) string {
	t.Helper()

	_, secret, err := s.apiTokens.Issue(t.Context(), apitoken.Spec{Owner: owner, Name: "t", CreatedBy: "test"})
	if err != nil {
		t.Fatal(err)
	}

	return secret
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

// expectNotification reads until the next notification of unit: tests running
// in parallel share the database, so the replay can hold theirs too.
func expectNotification(t *testing.T, conn *websocket.Conn, unit *domain.Unit, kind domain.NotificationKind) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	for {
		var msg notificationEventMessage
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			t.Fatalf("waiting for %s: %v", kind, err)
		}

		if msg.Unit.ID != unit.ID {
			continue
		}

		if msg.Type != domain.EventNotification || msg.Unit.Name != unit.Name || msg.Notification.Kind != kind {
			t.Errorf("message = %+v, want %s of %s", msg, kind, unit.Name)
		}

		return
	}
}
