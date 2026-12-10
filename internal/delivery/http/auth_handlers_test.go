package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"nilswitt.dev/tmd-kit/logout"
)

// fakeLogouts accepts the logout token "good", rejects "forged" as invalid
// and fails on anything else.
type fakeLogouts struct{}

func (fakeLogouts) BackchannelLogout(_ context.Context, rawToken string) error {
	switch rawToken {
	case "good":
		return nil
	case "forged":
		return fmt.Errorf("verify: %w", logout.ErrInvalid)
	default:
		return errors.New("database down")
	}
}

func TestHandleBackchannelLogout(t *testing.T) {
	t.Parallel()

	tests := []struct {
		token    string
		want     int
		wantBody string
	}{
		{"good", http.StatusOK, ""},
		{"forged", http.StatusBadRequest, `"invalid_request"`},
		{"", http.StatusBadRequest, `"invalid_request"`},
		{"other", http.StatusBadRequest, `"server_error"`},
	}
	for _, tc := range tests {
		t.Run(tc.token, func(t *testing.T) {
			t.Parallel()

			s := &Server{logouts: fakeLogouts{}}
			body := url.Values{"logout_token": {tc.token}}.Encode()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, backchannelLogoutPath, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			rec := httptest.NewRecorder()
			s.handleBackchannelLogout(rec, req)

			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}

			if !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Errorf("body = %q, want it to contain %q", rec.Body.String(), tc.wantBody)
			}

			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Error("response is cacheable")
			}
		})
	}
}
