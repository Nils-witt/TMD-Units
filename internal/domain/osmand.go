package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// OsmAndAttributePrefix starts the keys of the unit attributes that tracking
// apps report, so they can't collide with the attributes people set.
const OsmAndAttributePrefix = "osmand."

// MaxOsmAndClockSkew is how far in the future a report's timestamp may lie.
// Phones' clocks drift, but a report from further ahead would pin the unit's
// position until that time passed: older reports only go to the history.
const MaxOsmAndClockSkew = 10 * time.Minute

// knotsToMetersPerSecond converts the OsmAnd speed, which is in knots.
const knotsToMetersPerSecond = 1852.0 / 3600

// millisecondThreshold separates epoch seconds from epoch milliseconds: as
// seconds it is the year 33658, as milliseconds 2001.
const millisecondThreshold = 1e12

// ErrInvalidOsmAndReport means a report of the OsmAnd protocol can't be
// read; the wrapping error says why.
var ErrInvalidOsmAndReport = errors.New("invalid OsmAnd report")

// OsmAndReport is one location report of the OsmAnd protocol
// (https://www.traccar.org/osmand/), as tracking apps such as OsmAnd and
// Traccar Client send it.
type OsmAndReport struct {
	// DeviceID is the "id" or "deviceid" parameter: the unit's tracking key.
	DeviceID string
	// Position is nil when the app marked the fix invalid (valid=false); the
	// attributes still count.
	Position *Position
	// Attributes are every other parameter, keyed with OsmAndAttributePrefix
	// and ordered by key.
	Attributes []UnitAttribute
}

// osmAndPositionParams are the parameters that make up the position; every
// other one becomes an attribute.
var osmAndPositionParams = []string{
	"id", "deviceid", "lat", "lon", "location", "timestamp", "valid",
	"speed", "bearing", "heading", "altitude", "accuracy",
}

// osmAndAttributeTypes are the types of the attributes the protocol defines.
// The others get the type their value looks like.
var osmAndAttributeTypes = map[string]AttributeType{
	"batt":           AttributeNumber,
	"hdop":           AttributeNumber,
	"charge":         AttributeBoolean,
	"cell":           AttributeText,
	"wifi":           AttributeText,
	"driverUniqueId": AttributeText,
}

// ParseOsmAndReport reads the query or form parameters of an OsmAnd report.
// now is the time of a report without a timestamp. Measurements the apps
// mark unknown with a negative value (iOS reports -1 for speed and course)
// are left unknown.
func ParseOsmAndReport(params url.Values, now time.Time) (OsmAndReport, error) {
	report := OsmAndReport{DeviceID: firstParam(params, "id", "deviceid")}
	if report.DeviceID == "" {
		return report, fmt.Errorf("%w: id is missing", ErrInvalidOsmAndReport)
	}

	report.Attributes = osmAndAttributes(params)

	if valid := strings.ToLower(params.Get("valid")); valid == "false" || valid == "0" {
		return report, nil
	}

	pos, err := osmAndPosition(params, now)
	if err != nil {
		return report, err
	}

	report.Position = &pos

	return report, nil
}

func osmAndPosition(params url.Values, now time.Time) (Position, error) {
	var pos Position

	lat, lon, err := osmAndCoordinates(params)
	if err != nil {
		return pos, err
	}

	ts, err := parseOsmAndTimestamp(params.Get("timestamp"), now)
	if err != nil {
		return pos, err
	}

	pos = Position{Latitude: lat, Longitude: lon, Timestamp: ts}

	measurements := []struct {
		dst   **float64
		value string
		name  string
	}{
		{&pos.Height, params.Get("altitude"), "altitude"},
		{&pos.Accuracy, params.Get("accuracy"), "accuracy"},
		{&pos.Speed, params.Get("speed"), "speed"},
		{&pos.Course, firstParam(params, "bearing", "heading"), "bearing"},
	}
	for _, m := range measurements {
		if *m.dst, err = optionalNumber(m.value, m.name); err != nil {
			return pos, err
		}
	}

	normalizeMeasurements(&pos)

	if err := ValidatePosition(pos); err != nil {
		return pos, fmt.Errorf("%w: %w", ErrInvalidOsmAndReport, err)
	}

	return pos, nil
}

// normalizeMeasurements converts the speed from knots and turns the
// negative values apps send for "unknown" into nil.
func normalizeMeasurements(pos *Position) {
	if pos.Accuracy != nil && *pos.Accuracy < 0 {
		pos.Accuracy = nil
	}

	if pos.Speed != nil {
		if *pos.Speed < 0 {
			pos.Speed = nil
		} else {
			mps := *pos.Speed * knotsToMetersPerSecond
			pos.Speed = &mps
		}
	}

	if pos.Course != nil {
		if *pos.Course < 0 {
			pos.Course = nil
		} else {
			course := math.Mod(*pos.Course, 360)
			pos.Course = &course
		}
	}
}

// osmAndCoordinates reads lat and lon, or location as "lat,lon".
func osmAndCoordinates(params url.Values) (lat, lon float64, err error) {
	latText, lonText := params.Get("lat"), params.Get("lon")
	if latText == "" && lonText == "" {
		location := params.Get("location")
		if location == "" {
			return 0, 0, fmt.Errorf("%w: lat and lon or location are missing", ErrInvalidOsmAndReport)
		}

		var ok bool
		if latText, lonText, ok = strings.Cut(location, ","); !ok {
			return 0, 0, fmt.Errorf("%w: location must be latitude,longitude", ErrInvalidOsmAndReport)
		}
	}

	if lat, err = finiteNumber(latText, "lat"); err != nil {
		return 0, 0, err
	}

	if lon, err = finiteNumber(lonText, "lon"); err != nil {
		return 0, 0, err
	}

	return lat, lon, nil
}

// parseOsmAndTimestamp reads epoch seconds or milliseconds, RFC 3339, or
// "yyyy-MM-dd HH:mm:ss" (with or without the T) in UTC. Empty means now.
func parseOsmAndTimestamp(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return now.UTC(), nil
	}

	ts, err := parseTimestampValue(s)
	if err != nil {
		return time.Time{}, err
	}

	if ts.After(now.Add(MaxOsmAndClockSkew)) {
		return time.Time{}, fmt.Errorf("%w: timestamp lies more than %s in the future", ErrInvalidOsmAndReport, MaxOsmAndClockSkew)
	}

	return ts.UTC(), nil
}

func parseTimestampValue(s string) (time.Time, error) {
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return time.Time{}, fmt.Errorf("%w: timestamp must be a time after 1970", ErrInvalidOsmAndReport)
		}

		if n >= millisecondThreshold {
			return time.UnixMilli(int64(n)), nil
		}

		sec, frac := math.Modf(n)

		return time.Unix(int64(sec), int64(frac*float64(time.Second))), nil
	}

	for _, layout := range []string{time.RFC3339Nano, time.DateTime, "2006-01-02T15:04:05"} {
		if ts, err := time.Parse(layout, s); err == nil {
			return ts, nil
		}
	}

	return time.Time{}, fmt.Errorf("%w: timestamp must be epoch seconds or milliseconds, RFC 3339 or yyyy-MM-dd HH:mm:ss", ErrInvalidOsmAndReport)
}

// osmAndAttributes turns the parameters that aren't part of the position
// into attributes, ordered by key. Parameters whose key doesn't fit are left
// out, as are later ones whose key differs from an earlier one only in case.
func osmAndAttributes(params url.Values) []UnitAttribute {
	names := make([]string, 0, len(params))
	for name := range params {
		if !slices.Contains(osmAndPositionParams, name) {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	var attrs []UnitAttribute

	seen := make(map[string]bool, len(names))

	for _, name := range names {
		key := OsmAndAttributePrefix + stripControl(strings.TrimSpace(name))
		folded := strings.ToLower(key)

		if key == OsmAndAttributePrefix || utf8.RuneCountInString(key) > MaxAttributeKeyLength || seen[folded] {
			continue
		}

		seen[folded] = true

		typ, value := osmAndAttributeValue(name, params.Get(name))
		attrs = append(attrs, UnitAttribute{Key: key, Type: string(typ), Value: value})
	}

	return attrs
}

// osmAndAttributeValue types and encodes a parameter's value: by the
// protocol's type for the parameters it defines, otherwise as a number or
// boolean if it reads as one, and as text failing that.
func osmAndAttributeValue(name, raw string) (AttributeType, json.RawMessage) {
	raw = strings.TrimSpace(raw)

	typ, known := osmAndAttributeTypes[name]
	if !known || typ == AttributeNumber {
		if n, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			return AttributeNumber, mustJSON(n)
		}
	}

	// An unknown parameter's 1 and 0 were taken as numbers above.
	if !known || typ == AttributeBoolean {
		switch strings.ToLower(raw) {
		case "true", "1":
			return AttributeBoolean, mustJSON(true)
		case "false", "0":
			return AttributeBoolean, mustJSON(false)
		}
	}

	text := stripControl(raw)
	if utf8.RuneCountInString(text) > MaxAttributeTextLength {
		text = string([]rune(text)[:MaxAttributeTextLength])
	}

	return AttributeText, mustJSON(text)
}

// MergeReportedAttributes returns current with its reported attributes (those
// keyed with OsmAndAttributePrefix) replaced by reported. The others come
// first and keep their order. Reported attributes beyond MaxAttributes are
// left out; dropped says how many.
func MergeReportedAttributes(current, reported []UnitAttribute) (merged []UnitAttribute, dropped int) {
	for _, a := range current {
		if !IsReportedAttribute(a.Key) {
			merged = append(merged, a)
		}
	}

	room := max(MaxAttributes-len(merged), 0)
	if len(reported) > room {
		dropped = len(reported) - room
		reported = reported[:room]
	}

	merged = append(merged, reported...)
	if len(merged) == 0 {
		return nil, dropped
	}

	return merged, dropped
}

// IsReportedAttribute reports whether key belongs to an attribute that
// tracking apps report, which their next report replaces.
func IsReportedAttribute(key string) bool {
	return len(key) >= len(OsmAndAttributePrefix) && strings.EqualFold(key[:len(OsmAndAttributePrefix)], OsmAndAttributePrefix)
}

func firstParam(params url.Values, names ...string) string {
	for _, name := range names {
		if v := strings.TrimSpace(params.Get(name)); v != "" {
			return v
		}
	}

	return ""
}

// optionalNumber parses a finite number; empty is nil.
func optionalNumber(s, name string) (*float64, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil //nolint:nilnil // an empty parameter is an unknown measurement, not an error
	}

	n, err := finiteNumber(s, name)
	if err != nil {
		return nil, err
	}

	return &n, nil
}

func finiteNumber(s, name string) (float64, error) {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, fmt.Errorf("%w: %s must be a finite number", ErrInvalidOsmAndReport, name)
	}

	return n, nil
}

func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}

		return r
	}, s)
}

// mustJSON encodes a string, bool or finite number, which can't fail.
func mustJSON(v any) json.RawMessage {
	out, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("encode %T: %v", v, err))
	}

	return out
}
