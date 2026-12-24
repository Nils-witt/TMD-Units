package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"nilswitt.dev/tmd-kit/logout"

	"nilswitt.dev/tmd-units/internal/delivery/http/auth"
	"nilswitt.dev/tmd-units/internal/domain"
)

const (
	// uiConfigPath serves what the web UI needs to sign in.
	uiConfigPath = "/ui-config"
	// backchannelLogoutPath is where the provider reports that a user's
	// session there ended (OpenID Connect Back-Channel Logout 1.0).
	backchannelLogoutPath = "/api/auth/backchannel-logout"
	// maxLogoutRequestBytes caps the body of a request that stays
	// unauthenticated until its logout token is verified.
	maxLogoutRequestBytes = 64 << 10
)

// LogoutReceiver verifies a back-channel logout token and applies the logout
// it announces (logout.Service). An error wrapping logout.ErrInvalid rejects
// the token.
type LogoutReceiver interface {
	BackchannelLogout(ctx context.Context, rawToken string) error
}

// userResponse is the JSON shape of a user; it never includes the raw SSO
// identity.
type userResponse struct {
	ID       uint   `json:"id"`
	Username string `json:"username"`
	IsAdmin  bool   `json:"isAdmin"`
	// NotificationsOnly marks a notification receiver (see
	// notification_receivers.go).
	NotificationsOnly bool `json:"notificationsOnly"`
	SSO               bool `json:"sso"`
	// AdminManaged means the SSO provider's groups decide IsAdmin.
	AdminManaged bool `json:"adminManaged"`
	// Groups are the SSO provider's groups as of the last request.
	Groups    []groupRef `json:"groups"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

func (s *Server) toUserResponse(u *domain.User) userResponse {
	return userResponse{
		ID:                u.ID,
		Username:          u.Username,
		IsAdmin:           u.IsAdmin,
		NotificationsOnly: u.NotificationsOnly,
		SSO:               u.SSO(),
		AdminManaged:      s.adminManaged(u),
		Groups:            groupRefs(u.Groups),
		CreatedAt:         u.CreatedAt,
		UpdatedAt:         u.UpdatedAt,
	}
}

func groupRefs(groups []domain.Group) []groupRef {
	refs := make([]groupRef, len(groups))
	for i, g := range groups {
		refs[i] = groupRef{ID: g.ID, Name: g.Name}
	}

	return refs
}

// adminManaged reports whether u's administrator role is synced from the SSO
// provider's groups; a change made in the app would be undone at their next
// request.
func (s *Server) adminManaged(u *domain.User) bool {
	return u.SSO() && s.accessTokens.ManagesAdminRole()
}

// uiConfig is what the web UI needs before anyone has signed in: the public
// OpenID Connect client it signs in with (authorization code flow with
// PKCE). The access tokens it gets are this server's bearer tokens, so the
// provider must put the accepted audience (OIDC_AUDIENCE) in them.
type uiConfig struct {
	OIDC uiOIDCConfig `json:"oidc"`
}

type uiOIDCConfig struct {
	Issuer   string `json:"issuer"`
	ClientID string `json:"clientId"`
	// Scope is space-separated.
	Scope string `json:"scope"`
}

// handleUIConfig serves GET /ui-config, unauthenticated, since the UI needs
// it to sign in.
func (s *Server) handleUIConfig(w http.ResponseWriter, _ *http.Request) {
	o := s.cfg.OIDC
	writeJSON(w, http.StatusOK, uiConfig{OIDC: uiOIDCConfig{
		Issuer: o.Issuer, ClientID: o.ClientID, Scope: strings.Join(o.Scopes, " "),
	}})
}

// handleBackchannelLogout serves POST /api/auth/backchannel-logout. The
// provider calls it directly when a user's session there ends; the
// provider's access tokens issued before it are refused from then on, and
// the logout is shared with the other services. As the spec requires, it
// answers 200 or 400 with an OAuth-style JSON error, neither cacheable.
func (s *Server) handleBackchannelLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	r.Body = http.MaxBytesReader(w, r.Body, maxLogoutRequestBytes)

	rawToken := r.PostFormValue("logout_token")
	if rawToken == "" {
		writeLogoutError(w, "invalid_request", "missing logout_token")
		return
	}

	err := s.logouts.BackchannelLogout(r.Context(), rawToken)

	switch {
	case err == nil:
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, logout.ErrInvalid):
		slog.WarnContext(r.Context(), "rejected back-channel logout token", "err", err)
		writeLogoutError(w, "invalid_request", "invalid logout_token")
	default:
		slog.ErrorContext(r.Context(), "failed to apply back-channel logout", "err", err)
		writeLogoutError(w, "server_error", "failed to revoke sessions")
	}
}

func writeLogoutError(w http.ResponseWriter, code, description string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": code, "error_description": description})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	// The token's user comes without groups; loading them here keeps that
	// query off every other request.
	user, err := s.auth.GetUser(r.Context(), auth.UserFromContext(r.Context()).ID)
	if err != nil {
		slog.Error("load current user", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")

		return
	}

	writeJSON(w, http.StatusOK, s.toUserResponse(user))
}
