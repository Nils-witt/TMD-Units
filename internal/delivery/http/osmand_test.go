package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-units/internal/domain"
	"nilswitt.dev/tmd-units/internal/usecase/tracking"
)

const osmandKey = tracking.KeyPrefix + "secret"

// fakeTrackingKeys knows one key, osmandKey.
type fakeTrackingKeys struct {
	key     domain.TrackingKey
	touched int
}

func (f *fakeTrackingKeys) Create(context.Context, *domain.TrackingKey) error { return nil }

func (f *fakeTrackingKeys) List(context.Context, uuid.UUID) ([]domain.TrackingKey, error) {
	return []domain.TrackingKey{f.key}, nil
}

func (f *fakeTrackingKeys) Delete(context.Context, uuid.UUID, uuid.UUID) (*domain.TrackingKey, error) {
	return nil, domain.ErrTrackingKeyNotFound
}

func (f *fakeTrackingKeys) FindByHash(_ context.Context, hash []byte) (*domain.TrackingKey, error) {
	if string(hash) != string(f.key.KeyHash) {
		return nil, domain.ErrTrackingKeyNotFound
	}

	key := f.key

	return &key, nil
}

func (f *fakeTrackingKeys) Touch(_ context.Context, _ uuid.UUID, at time.Time) error {
	f.touched++
	f.key.LastUsedAt = &at

	return nil
}

type report struct {
	unitID uuid.UUID
	pos    *domain.Position
	attrs  []domain.UnitAttribute
	by     *domain.User
}

type fakeReporter struct {
	mu      sync.Mutex
	reports []report
	err     error
}

func (f *fakeReporter) ReportPosition(_ context.Context, unitID uuid.UUID, pos *domain.Position, attrs []domain.UnitAttribute, by *domain.User) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.reports = append(f.reports, report{unitID, pos, attrs, by})

	return f.err
}

func newOsmAndServer(t *testing.T) (*Server, *fakeTrackingKeys, *fakeReporter) {
	t.Helper()

	creator := &domain.User{ID: 4, Username: "disp"}
	keys := &fakeTrackingKeys{key: domain.TrackingKey{
		ID: uuid.New(), UnitID: uuid.New(), KeyHash: tracking.HashKey(osmandKey), CreatedByID: &creator.ID, CreatedBy: creator,
	}}
	reporter := &fakeReporter{}

	return &Server{tracking: tracking.NewService(keys, reporter), osmand: newOsmAndLimits()}, keys, reporter
}

func osmandRequest(t *testing.T, method, query string) *http.Request {
	t.Helper()

	var r *http.Request
	if method == http.MethodPost {
		r = httptest.NewRequestWithContext(t.Context(), method, osmandPath, strings.NewReader(query))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		r = httptest.NewRequestWithContext(t.Context(), method, osmandPath+"?"+query, nil)
	}

	r.RemoteAddr = peerAddr

	return r
}

func TestOsmAndReport(t *testing.T) {
	t.Parallel()

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()

			s, keys, reporter := newOsmAndServer(t)
			query := url.Values{"id": {osmandKey}, "lat": {"52.5"}, "lon": {"13.4"}, "speed": {"1"}, "batt": {"77"}}.Encode()

			w := httptest.NewRecorder()
			s.handleOsmAnd(w, osmandRequest(t, method, query))

			if w.Code != http.StatusOK || w.Body.Len() != 0 {
				t.Fatalf("status = %d, body %q; want 200 and empty", w.Code, w.Body)
			}

			if len(reporter.reports) != 1 {
				t.Fatalf("got %d reports, want 1", len(reporter.reports))
			}

			got := reporter.reports[0]
			if got.unitID != keys.key.UnitID || got.by == nil || got.by.ID != 4 || got.pos == nil || got.pos.Latitude != 52.5 ||
				len(got.attrs) != 1 || got.attrs[0].Key != "osmand.batt" {
				t.Errorf("report = %+v", got)
			}

			if keys.touched != 1 {
				t.Errorf("touched %d times, want 1", keys.touched)
			}

			// Within a minute the last use isn't written again.
			s.handleOsmAnd(httptest.NewRecorder(), osmandRequest(t, method, query))

			if keys.touched != 1 {
				t.Errorf("touched %d times after a second report, want 1", keys.touched)
			}
		})
	}
}

func TestOsmAndReportRefused(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, query string
		reportErr   error
		want        int
	}{
		{"no id", "lat=1&lon=2", nil, http.StatusBadRequest},
		{"unknown key", "id=" + tracking.KeyPrefix + "other&lat=1&lon=2", nil, http.StatusNotFound},
		{"not a key", "id=12345&lat=1&lon=2", nil, http.StatusNotFound},
		{"no coordinates", "id=" + osmandKey, nil, http.StatusBadRequest},
		{"synced unit", "id=" + osmandKey + "&lat=1&lon=2", domain.ErrUnitSynced, http.StatusConflict},
		{"deleted unit", "id=" + osmandKey + "&lat=1&lon=2", domain.ErrUnitNotFound, http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s, _, reporter := newOsmAndServer(t)
			reporter.err = tt.reportErr

			w := httptest.NewRecorder()
			s.handleOsmAnd(w, osmandRequest(t, http.MethodGet, tt.query))

			if w.Code != tt.want {
				t.Errorf("status = %d, want %d (%s)", w.Code, tt.want, w.Body)
			}
		})
	}
}

func TestOsmAndUnknownKeysLimited(t *testing.T) {
	t.Parallel()

	s, _, reporter := newOsmAndServer(t)
	unknown := "id=" + tracking.KeyPrefix + "guess&lat=1&lon=2"

	for i := range failedKeyBurst {
		w := httptest.NewRecorder()
		s.handleOsmAnd(w, osmandRequest(t, http.MethodGet, unknown))

		if w.Code != http.StatusNotFound {
			t.Fatalf("try %d: status = %d, want 404", i, w.Code)
		}
	}

	// Once a client has used up its tries, even the right key waits.
	for _, query := range []string{unknown, "id=" + osmandKey + "&lat=1&lon=2"} {
		w := httptest.NewRecorder()
		s.handleOsmAnd(w, osmandRequest(t, http.MethodGet, query))

		if w.Code != http.StatusTooManyRequests {
			t.Errorf("%s: status = %d, want 429", query, w.Code)
		}
	}

	if len(reporter.reports) != 0 {
		t.Errorf("got %d reports, want none", len(reporter.reports))
	}

	// Another client is not affected.
	r := osmandRequest(t, http.MethodGet, "id="+osmandKey+"&lat=1&lon=2")
	r.RemoteAddr = clientIP + ":1"

	w := httptest.NewRecorder()
	s.handleOsmAnd(w, r)

	if w.Code != http.StatusOK {
		t.Errorf("other client: status = %d, want 200", w.Code)
	}
}

func TestOsmAndReportsPerKeyLimited(t *testing.T) {
	t.Parallel()

	s, _, _ := newOsmAndServer(t)
	query := "id=" + osmandKey + "&lat=1&lon=2"

	for i := range keyBurst {
		w := httptest.NewRecorder()
		s.handleOsmAnd(w, osmandRequest(t, http.MethodGet, query))

		if w.Code != http.StatusOK {
			t.Fatalf("report %d: status = %d, want 200", i, w.Code)
		}
	}

	w := httptest.NewRecorder()
	s.handleOsmAnd(w, osmandRequest(t, http.MethodGet, query))

	if w.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want 429", w.Code)
	}
}

func TestOsmAndBodyLimit(t *testing.T) {
	t.Parallel()

	s, _, reporter := newOsmAndServer(t)
	query := "id=" + osmandKey + "&lat=1&lon=2&pad=" + strings.Repeat("x", maxOsmAndBody)

	w := httptest.NewRecorder()
	s.handleOsmAnd(w, osmandRequest(t, http.MethodPost, query))

	if w.Code != http.StatusBadRequest || len(reporter.reports) != 0 {
		t.Errorf("status = %d with %d reports, want 400 and none", w.Code, len(reporter.reports))
	}
}

func TestRateLimiter(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := newRateLimiter(1, 2)
	l.now = func() time.Time { return now }

	for i, want := range []bool{true, true, false} {
		if got := l.allow("a"); got != want {
			t.Fatalf("token %d: allow = %t, want %t", i, got, want)
		}
	}

	if !l.exhausted("a") || l.exhausted("b") {
		t.Error("exhausted: want a and not b")
	}

	now = now.Add(time.Second)

	if !l.allow("a") || l.allow("a") {
		t.Error("want one token back after a second")
	}

	now = now.Add(time.Minute)

	l.allow("b")

	if _, ok := l.buckets["a"]; ok {
		t.Error("the full bucket of a was not forgotten")
	}
}
