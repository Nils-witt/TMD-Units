package server

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestRealIP(t *testing.T) {
	t.Parallel()

	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("::1/128")}

	tests := []struct {
		name    string
		remote  string
		headers map[string][]string
		want    string
	}{
		{"no headers", peerAddr, nil, peerAddr},
		{"untrusted peer ignores headers", "203.0.113.9:1234", map[string][]string{headerForwardedFor: {clientIP}}, "203.0.113.9:1234"},
		{"single hop", peerAddr, map[string][]string{headerForwardedFor: {clientIP}}, clientIP},
		{"spoofed entry left of client", peerAddr, map[string][]string{headerForwardedFor: {"1.2.3.4, 198.51.100.1"}}, clientIP},
		{"skips trusted hops", peerAddr, map[string][]string{headerForwardedFor: {"198.51.100.1, 10.0.0.2", "10.0.0.3"}}, clientIP},
		{"all hops trusted", peerAddr, map[string][]string{headerForwardedFor: {"10.0.0.3, 10.0.0.2"}}, "10.0.0.3"},
		{"stops at malformed entry", peerAddr, map[string][]string{headerForwardedFor: {"198.51.100.1, garbage, 10.0.0.2"}}, "10.0.0.2"},
		{"malformed only", peerAddr, map[string][]string{headerForwardedFor: {"garbage"}}, peerAddr},
		{"entry with port", peerAddr, map[string][]string{headerForwardedFor: {"[2001:db8::1]:443"}}, "2001:db8::1"},
		{"x-real-ip", "[::1]:1234", map[string][]string{"X-Real-Ip": {clientIP}}, clientIP},
		{"ipv4-mapped peer", "[::ffff:10.0.0.1]:1234", map[string][]string{headerForwardedFor: {clientIP}}, clientIP},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got string

			h := realIP(trusted, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.RemoteAddr }))
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)

			req.RemoteAddr = tt.remote
			maps.Copy(req.Header, tt.headers)

			h.ServeHTTP(httptest.NewRecorder(), req)

			if got != tt.want {
				t.Errorf("RemoteAddr = %q, want %q", got, tt.want)
			}
		})
	}
}
