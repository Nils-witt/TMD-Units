package units

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-units/internal/domain"

	"github.com/google/uuid"
)

func TestNormalizeSymbol(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      *domain.UnitSymbol
		want    *domain.UnitSymbol
		wantErr error
	}{
		{name: "nil", in: nil, want: nil},
		{name: caseEmpty, in: &domain.UnitSymbol{Grundzeichen: " "}, want: nil},
		{
			name: "trimmed",
			in:   &domain.UnitSymbol{Grundzeichen: " fahrzeug ", Organisation: "feuerwehr"},
			want: &domain.UnitSymbol{Grundzeichen: symbolVehicle, Organisation: "feuerwehr"},
		},
		{name: "invalid", in: &domain.UnitSymbol{Einheit: "<svg>"}, wantErr: ErrInvalidSymbol},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := normalizeSymbol(tt.in)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestNormalizeTacticalName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      *domain.TacticalName
		want    *domain.TacticalName
		wantErr error
	}{
		{name: "nil", in: nil, want: nil},
		{name: caseEmpty, in: &domain.TacticalName{Organisation: " "}, want: nil},
		{
			name: "trimmed",
			in:   &domain.TacticalName{Organisation: " Rotkreuz ", RegionalAssociation: "Musterstadt", Number: "1"},
			want: &domain.TacticalName{Organisation: "Rotkreuz", RegionalAssociation: "Musterstadt", Number: "1"},
		},
		{name: "too long", in: &domain.TacticalName{Function: strings.Repeat("x", MaxTacticalNamePartLength+1)}, wantErr: ErrInvalidTacticalName},
		{name: "control character", in: &domain.TacticalName{Number: "1\n2"}, wantErr: ErrInvalidTacticalName},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := normalizeTacticalName(tt.in)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSamePosition(t *testing.T) {
	t.Parallel()

	f := func(v float64) *float64 { return &v }
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	at := func(lat, lon float64, height *float64, ts time.Time) *domain.Unit {
		return &domain.Unit{Latitude: &lat, Longitude: &lon, Height: height, PositionTimestamp: &ts}
	}

	withAccuracy := func(u *domain.Unit, accuracy *float64) *domain.Unit {
		u.Accuracy = accuracy
		return u
	}
	withMotion := func(u *domain.Unit, speed, course *float64) *domain.Unit {
		u.Speed, u.Course = speed, course
		return u
	}

	tests := []struct {
		name string
		a, b *domain.Unit
		want bool
	}{
		{name: "both none", a: &domain.Unit{}, b: &domain.Unit{}, want: true},
		{name: "set", a: &domain.Unit{}, b: at(1, 2, nil, ts), want: false},
		{name: "cleared", a: at(1, 2, nil, ts), b: &domain.Unit{}, want: false},
		{name: "equal", a: at(1, 2, f(3), ts), b: at(1, 2, f(3), ts.In(time.Local)), want: true},
		{name: "moved", a: at(1, 2, nil, ts), b: at(1, 2.5, nil, ts), want: false},
		{name: "height added", a: at(1, 2, nil, ts), b: at(1, 2, f(3), ts), want: false},
		{name: "remeasured", a: at(1, 2, nil, ts), b: at(1, 2, nil, ts.Add(time.Second)), want: false},
		{name: "accuracy changed", a: withAccuracy(at(1, 2, nil, ts), f(5)), b: withAccuracy(at(1, 2, nil, ts), f(10)), want: false},
		{name: "accuracy equal", a: withAccuracy(at(1, 2, nil, ts), f(5)), b: withAccuracy(at(1, 2, nil, ts), f(5)), want: true},
		{name: "speed changed", a: withMotion(at(1, 2, nil, ts), f(5), nil), b: withMotion(at(1, 2, nil, ts), f(6), nil), want: false},
		{name: "course added", a: withMotion(at(1, 2, nil, ts), nil, nil), b: withMotion(at(1, 2, nil, ts), nil, f(90)), want: false},
		{name: "motion equal", a: withMotion(at(1, 2, nil, ts), f(5), f(90)), b: withMotion(at(1, 2, nil, ts), f(5), f(90)), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := samePosition(tt.a, tt.b); got != tt.want {
				t.Errorf("samePosition = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestInputOfRoundTrips(t *testing.T) {
	t.Parallel()

	lat, lon, height, accuracy, speed, course := 1.0, 2.0, 3.0, 4.0, 5.0, 6.0
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	unit := domain.Unit{
		Name: unitAlpha, Latitude: &lat, Longitude: &lon, Height: &height, Accuracy: &accuracy,
		Speed: &speed, Course: &course, PositionTimestamp: &ts,
		Symbol: &domain.UnitSymbol{Grundzeichen: symbolVehicle},
	}

	var got domain.Unit
	if err := apply(&got, inputOf(&unit)); err != nil {
		t.Fatal(err)
	}

	if got.Name != unit.Name || !samePosition(&got, &unit) || *got.Symbol != *unit.Symbol || got.TacticalName != nil {
		t.Errorf("got %+v, want %+v", got, unit)
	}

	if in := inputOf(&domain.Unit{Name: unitBravo}); in.Position != nil {
		t.Errorf("unit without position: got position %+v", in.Position)
	}
}

func TestApplyValidatesAccuracy(t *testing.T) {
	t.Parallel()

	f := func(v float64) *float64 { return &v }

	tests := []struct {
		name     string
		accuracy *float64
		wantErr  error
	}{
		{name: "unknown", accuracy: nil},
		{name: "zero", accuracy: f(0)},
		{name: "positive", accuracy: f(12.5)},
		{name: "negative", accuracy: f(-1), wantErr: ErrInvalidPosition},
		{name: "infinite", accuracy: f(math.Inf(1)), wantErr: ErrInvalidPosition},
		{name: "nan", accuracy: f(math.NaN()), wantErr: ErrInvalidPosition},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var unit domain.Unit

			in := Input{Name: unitAlpha, Position: &Position{Latitude: 1, Longitude: 2, Accuracy: tt.accuracy, Timestamp: time.Now()}}

			err := apply(&unit, in)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if err == nil && !equalPtr(unit.Accuracy, tt.accuracy) {
				t.Errorf("accuracy = %v, want %v", unit.Accuracy, tt.accuracy)
			}
		})
	}
}

func TestApplyValidatesMotion(t *testing.T) {
	t.Parallel()

	f := func(v float64) *float64 { return &v }

	tests := []struct {
		name          string
		speed, course *float64
		wantErr       error
	}{
		{name: "unknown"},
		{name: "stationary", speed: f(0), course: f(0)},
		{name: "moving", speed: f(13.9), course: f(359.9)},
		{name: "negative speed", speed: f(-1), wantErr: ErrInvalidPosition},
		{name: "infinite speed", speed: f(math.Inf(1)), wantErr: ErrInvalidPosition},
		{name: "nan speed", speed: f(math.NaN()), wantErr: ErrInvalidPosition},
		{name: "negative course", course: f(-1), wantErr: ErrInvalidPosition},
		{name: "full circle course", course: f(360), wantErr: ErrInvalidPosition},
		{name: "nan course", course: f(math.NaN()), wantErr: ErrInvalidPosition},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var unit domain.Unit

			in := Input{Name: unitAlpha, Position: &Position{
				Latitude: 1, Longitude: 2, Speed: tt.speed, Course: tt.course, Timestamp: time.Now(),
			}}

			err := apply(&unit, in)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if err == nil && (!equalPtr(unit.Speed, tt.speed) || !equalPtr(unit.Course, tt.course)) {
				t.Errorf("speed, course = %v, %v, want %v, %v", unit.Speed, unit.Course, tt.speed, tt.course)
			}
		})
	}
}

func TestChanged(t *testing.T) {
	t.Parallel()

	lat, lon, other := 1.0, 2.0, 3.0
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	base := func() domain.Unit {
		return domain.Unit{
			Name: unitAlpha, Latitude: &lat, Longitude: &lon, PositionTimestamp: &ts,
			Symbol: &domain.UnitSymbol{Grundzeichen: symbolVehicle}, TacticalName: &domain.TacticalName{Number: "1"},
		}
	}

	tests := []struct {
		name   string
		change func(u *domain.Unit)
		want   []Field
	}{
		{"nothing", func(_ *domain.Unit) {}, nil},
		{"equal copies", func(u *domain.Unit) {
			u.Symbol = &domain.UnitSymbol{Grundzeichen: symbolVehicle}
			u.Latitude = &[]float64{lat}[0]
		}, nil},
		{"name", func(u *domain.Unit) { u.Name = unitBravo }, []Field{FieldName}},
		{"position", func(u *domain.Unit) { u.Latitude = &other }, []Field{FieldPosition}},
		{"position cleared", func(u *domain.Unit) { u.Latitude, u.Longitude, u.PositionTimestamp = nil, nil, nil }, []Field{FieldPosition}},
		{"symbol and tactical name", func(u *domain.Unit) {
			u.Symbol = nil
			u.TacticalName = &domain.TacticalName{Number: "2"}
		}, []Field{FieldSymbol, FieldTacticalName}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			a, b := base(), base()
			tt.change(&b)

			if got := Changed(&a, &b); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNormalizeRequests(t *testing.T) {
	t.Parallel()

	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	got, err := normalizeRequests(uuid.Nil, []StatusRequest{{Code: 9, Timestamp: ts}, {Code: 0, Timestamp: ts}})
	if err != nil || len(got) != 2 || got[0].Code != 0 || got[1].Code != 9 {
		t.Errorf("got %+v, %v; want 0 and 9 by code", got, err)
	}

	for _, in := range [][]StatusRequest{
		{{Code: 3, Timestamp: ts}},
		{{Code: 5, Timestamp: ts}, {Code: 5, Timestamp: ts.Add(time.Second)}},
	} {
		if _, err := normalizeRequests(uuid.Nil, in); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("%+v: err = %v, want ErrInvalidRequest", in, err)
		}
	}

	for code, want := range map[int]bool{0: true, 1: false, 3: false, 5: true, 6: false, 9: true} {
		if IsRequestCode(code) != want {
			t.Errorf("IsRequestCode(%d) = %v", code, !want)
		}
	}
}
