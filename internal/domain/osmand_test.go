package domain

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

const deviceKey = "tmd_units_osmand_k"

var reportNow = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func TestParseOsmAndReportPosition(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		query string
		want  Position
	}{
		{
			name:  "lat and lon, no timestamp",
			query: "id=" + deviceKey + "&lat=52.5&lon=13.4",
			want:  Position{Latitude: 52.5, Longitude: 13.4, Timestamp: reportNow},
		},
		{
			name:  "location and deviceid",
			query: "deviceid=" + deviceKey + "&location=52.5,13.4&timestamp=1797768000",
			want:  Position{Latitude: 52.5, Longitude: 13.4, Timestamp: time.Unix(1797768000, 0).UTC()},
		},
		{
			name:  "epoch milliseconds",
			query: "id=" + deviceKey + "&lat=1&lon=2&timestamp=1797768000123",
			want:  Position{Latitude: 1, Longitude: 2, Timestamp: time.UnixMilli(1797768000123).UTC()},
		},
		{
			name:  "RFC 3339 with offset",
			query: "id=" + deviceKey + "&lat=1&lon=2&timestamp=" + url.QueryEscape("2026-12-20T12:30:00+01:00"),
			want:  Position{Latitude: 1, Longitude: 2, Timestamp: time.Date(2026, 12, 20, 11, 30, 0, 0, time.UTC)},
		},
		{
			name:  "date and time in UTC",
			query: "id=" + deviceKey + "&lat=1&lon=2&timestamp=" + url.QueryEscape("2026-12-20 11:00:00"),
			want:  Position{Latitude: 1, Longitude: 2, Timestamp: time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)},
		},
		{
			name:  "measurements, speed in knots, heading",
			query: "id=" + deviceKey + "&lat=1&lon=2&speed=10&heading=370&altitude=35.5&accuracy=4",
			want: Position{
				Latitude: 1, Longitude: 2, Timestamp: reportNow,
				Speed: new(10 * 1852.0 / 3600), Course: new(10.0), Height: new(35.5), Accuracy: new(4.0),
			},
		},
		{
			name:  "bearing wins over heading",
			query: "id=" + deviceKey + "&lat=1&lon=2&bearing=90&heading=180",
			want:  Position{Latitude: 1, Longitude: 2, Timestamp: reportNow, Course: new(90.0)},
		},
		{
			name:  "negative means unknown",
			query: "id=" + deviceKey + "&lat=1&lon=2&speed=-1&bearing=-1&accuracy=-1",
			want:  Position{Latitude: 1, Longitude: 2, Timestamp: reportNow},
		},
		{
			name:  "negative altitude stays",
			query: "id=" + deviceKey + "&lat=1&lon=2&altitude=-12",
			want:  Position{Latitude: 1, Longitude: 2, Timestamp: reportNow, Height: new(-12.0)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			report, err := ParseOsmAndReport(mustQuery(t, tt.query), reportNow)
			if err != nil {
				t.Fatal(err)
			}

			if report.DeviceID != deviceKey {
				t.Errorf("DeviceID = %q, want %q", report.DeviceID, deviceKey)
			}

			if report.Position == nil {
				t.Fatal("Position = nil")
			}

			if !samePosition(*report.Position, tt.want) {
				t.Errorf("Position = %s, want %s", formatPosition(*report.Position), formatPosition(tt.want))
			}
		})
	}
}

func TestParseOsmAndReportInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, query string
	}{
		{"no id", "lat=1&lon=2"},
		{"no coordinates", "id=k"},
		{"only lat", "id=k&lat=1"},
		{"location without comma", "id=k&location=1"},
		{"latitude out of range", "id=k&lat=91&lon=2"},
		{"longitude out of range", "id=k&lat=1&lon=181"},
		{"not a number", "id=k&lat=x&lon=2"},
		{"NaN", "id=k&lat=NaN&lon=2"},
		{"infinite speed", "id=k&lat=1&lon=2&speed=Inf"},
		{"garbled timestamp", "id=k&lat=1&lon=2&timestamp=yesterday"},
		{"timestamp too far ahead", "id=k&lat=1&lon=2&timestamp=" + url.QueryEscape(reportNow.Add(11*time.Minute).Format(time.RFC3339))},
		{"timestamp before 1970", "id=k&lat=1&lon=2&timestamp=-5"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := ParseOsmAndReport(mustQuery(t, tt.query), reportNow)
			if !errors.Is(err, ErrInvalidOsmAndReport) {
				t.Errorf("err = %v, want ErrInvalidOsmAndReport", err)
			}
		})
	}
}

func TestParseOsmAndReportClockSkew(t *testing.T) {
	t.Parallel()

	ahead := reportNow.Add(MaxOsmAndClockSkew - time.Second)

	report, err := ParseOsmAndReport(mustQuery(t, "id=k&lat=1&lon=2&timestamp="+url.QueryEscape(ahead.Format(time.RFC3339))), reportNow)
	if err != nil {
		t.Fatal(err)
	}

	if !report.Position.Timestamp.Equal(ahead) {
		t.Errorf("Timestamp = %s, want %s", report.Position.Timestamp, ahead)
	}
}

func TestParseOsmAndReportInvalidFix(t *testing.T) {
	t.Parallel()

	// Without a valid fix the coordinates don't count, not even bad ones.
	for _, valid := range []string{"false", "0", "FALSE"} {
		report, err := ParseOsmAndReport(mustQuery(t, "id=k&valid="+valid+"&lat=999&batt=40"), reportNow)
		if err != nil {
			t.Fatalf("valid=%s: %v", valid, err)
		}

		if report.Position != nil {
			t.Errorf("valid=%s: Position = %v, want nil", valid, report.Position)
		}

		if !sameAttributes(report.Attributes, []UnitAttribute{attr("osmand.batt", "number", `40`)}) {
			t.Errorf("valid=%s: Attributes = %v", valid, report.Attributes)
		}
	}
}

func TestParseOsmAndReportAttributes(t *testing.T) {
	t.Parallel()

	query := url.Values{
		"id": {"k"}, "lat": {"1"}, "lon": {"2"}, "valid": {"true"}, "speed": {"3"},
		"batt":           {"87.5"},
		"charge":         {"1"},
		"hdop":           {"0.9"},
		"cell":           {"262,1,4711,815"},
		"wifi":           {"aa:bb:cc:dd:ee:ff,-60"},
		"driverUniqueId": {"1234"},
		"motion":         {"true"},
		"steps":          {"0"},
		"note":           {" on\x07 duty "},
		"long":           {strings.Repeat("x", MaxAttributeTextLength+5)},
		" ":              {"no key"},
		strings.Repeat("k", MaxAttributeKeyLength): {"key too long"},
	}

	report, err := ParseOsmAndReport(query, reportNow)
	if err != nil {
		t.Fatal(err)
	}

	want := []UnitAttribute{
		attr("osmand.batt", "number", `87.5`),
		attr("osmand.cell", "text", `"262,1,4711,815"`),
		attr("osmand.charge", "boolean", `true`),
		attr("osmand.driverUniqueId", "text", `"1234"`),
		attr("osmand.hdop", "number", `0.9`),
		attr("osmand.long", "text", `"`+strings.Repeat("x", MaxAttributeTextLength)+`"`),
		attr("osmand.motion", "boolean", `true`),
		attr("osmand.note", "text", `"on duty"`),
		attr("osmand.steps", "number", `0`),
		attr("osmand.wifi", "text", `"aa:bb:cc:dd:ee:ff,-60"`),
	}
	if !sameAttributes(report.Attributes, want) {
		t.Errorf("Attributes =\n%v\nwant\n%v", report.Attributes, want)
	}

	// They must pass the unit's own attribute rules.
	if _, err := normalizeAttributes(report.Attributes); err != nil {
		t.Errorf("normalizeAttributes: %v", err)
	}
}

func TestMergeReportedAttributes(t *testing.T) {
	t.Parallel()

	current := []UnitAttribute{
		attr("Kennzeichen", "text", `"B-RK 1"`),
		attr("osmand.batt", "number", `90`),
		attr("OSMAND.old", "text", `"x"`),
		attr("Funk", "text", `"12"`),
	}
	reported := []UnitAttribute{attr("osmand.batt", "number", `80`), attr("osmand.charge", "boolean", `false`)}

	merged, dropped := MergeReportedAttributes(current, reported)
	want := []UnitAttribute{
		attr("Kennzeichen", "text", `"B-RK 1"`),
		attr("Funk", "text", `"12"`),
		attr("osmand.batt", "number", `80`),
		attr("osmand.charge", "boolean", `false`),
	}

	if dropped != 0 || !sameAttributes(merged, want) {
		t.Errorf("merged = %v (dropped %d), want %v", merged, dropped, want)
	}

	if merged, _ := MergeReportedAttributes(reported, nil); merged != nil {
		t.Errorf("merging nothing over reported only = %v, want nil", merged)
	}
}

func TestMergeReportedAttributesLimit(t *testing.T) {
	t.Parallel()

	current := make([]UnitAttribute, MaxAttributes-1)
	for i := range current {
		current[i] = attr("a"+strings.Repeat("x", i), "text", `"x"`)
	}

	reported := []UnitAttribute{attr("osmand.a", "number", `1`), attr("osmand.b", "number", `2`), attr("osmand.c", "number", `3`)}

	merged, dropped := MergeReportedAttributes(current, reported)
	if len(merged) != MaxAttributes || dropped != 2 || merged[MaxAttributes-1].Key != "osmand.a" {
		t.Errorf("got %d attributes, last %q, dropped %d; want %d, osmand.a, 2", len(merged), merged[len(merged)-1].Key, dropped, MaxAttributes)
	}

	full := append(slices.Clone(current), attr("b", "text", `"x"`), attr("c", "text", `"x"`))

	merged, dropped = MergeReportedAttributes(full, reported)
	if len(merged) != MaxAttributes+1 || dropped != 3 {
		t.Errorf("over the limit already: got %d attributes, dropped %d; want %d, 3", len(merged), dropped, MaxAttributes+1)
	}
}

func mustQuery(t *testing.T, query string) url.Values {
	t.Helper()

	v, err := url.ParseQuery(query)
	if err != nil {
		t.Fatal(err)
	}

	return v
}

func samePosition(a, b Position) bool {
	return a.Latitude == b.Latitude && a.Longitude == b.Longitude && a.Timestamp.Equal(b.Timestamp) &&
		closePtr(a.Height, b.Height) && closePtr(a.Accuracy, b.Accuracy) &&
		closePtr(a.Speed, b.Speed) && closePtr(a.Course, b.Course)
}

func closePtr(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}

	return math.Abs(*a-*b) < 1e-9
}

func formatPosition(p Position) string {
	f := func(v *float64) any {
		if v == nil {
			return "-"
		}

		return *v
	}

	return fmt.Sprintf("%s %v,%v h=%v acc=%v v=%v c=%v", p.Timestamp.Format(time.RFC3339Nano), p.Latitude, p.Longitude,
		f(p.Height), f(p.Accuracy), f(p.Speed), f(p.Course))
}
