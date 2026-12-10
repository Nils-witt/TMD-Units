package domain

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// maxSettingsURLLength bounds the stored URL, which ends up in every response
// header.
const maxSettingsURLLength = 2048

// ErrInvalidSettings is wrapped by the errors for invalid settings.
var ErrInvalidSettings = errors.New("invalid settings")

// Settings are the instance-wide settings administrators change in the web
// UI. Zero values mean the default.
type Settings struct {
	// MapStyleURL is the MapLibre style JSON the map loads; empty uses the
	// built-in OpenStreetMap style.
	MapStyleURL string
}

// Validate reports the first invalid field, wrapping ErrInvalidSettings.
func (s Settings) Validate() error {
	if s.MapStyleURL == "" {
		return nil
	}

	if len(s.MapStyleURL) > maxSettingsURLLength {
		return fmt.Errorf("%w: mapStyleUrl must be at most %d characters", ErrInvalidSettings, maxSettingsURLLength)
	}

	u, err := url.Parse(s.MapStyleURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return fmt.Errorf("%w: mapStyleUrl must be an absolute http(s) URL", ErrInvalidSettings)
	}
	// The origin goes into the Content-Security-Policy, where characters
	// such as ';' would start another directive.
	if strings.Trim(u.Host, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-:[]") != "" {
		return fmt.Errorf("%w: mapStyleUrl has an invalid host", ErrInvalidSettings)
	}

	return nil
}

// MapOrigin is the origin (scheme and host) of MapStyleURL, or "" when it is
// unset. The browser must be allowed to load the style, and the tiles,
// sprites and fonts it references, from there.
func (s Settings) MapOrigin() string {
	u, err := url.Parse(s.MapStyleURL)
	if s.MapStyleURL == "" || err != nil {
		return ""
	}

	return u.Scheme + "://" + u.Host
}
