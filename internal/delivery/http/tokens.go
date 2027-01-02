package http

import (
	"net/http"
	"path"

	"github.com/gin-gonic/gin"

	kitauth "nilswitt.dev/tmd-kit/auth"
	"nilswitt.dev/tmd-kit/tokens"
	"nilswitt.dev/tmd-kit/tokens/tokenhttp"

	"nilswitt.dev/tmd-units/internal/usecase/audit"
)

// registerTokenRoutes serves tmd-kit's token routes on r: the caller's own
// API tokens and, for members of ADMIN_GROUP, those of service accounts.
// They require a full sign-in with the provider (kitauth.Principal.IsOIDC),
// so no API token, API key or read-only access token can mint more. This
// server has no MCP endpoint, so it issues no MCP tokens.
func (s *Server) registerTokenRoutes(r gin.IRouter) {
	tokenhttp.Register(r, tokenhttp.Options{
		Config:         s.cfg.Tokens,
		APITokens:      s.apiTokens,
		AdminGroup:     s.cfg.OIDC.AdminGroup,
		ServiceAccount: s.auth.CheckServiceAccount,
	})
}

// recordTokenChanges records a token created or revoked through tmd-kit's
// routes in the audit log.
func (s *Server) recordTokenChanges(c *gin.Context) {
	c.Next()

	var (
		action audit.Action
		id     string
	)

	switch status := c.Writer.Status(); {
	case c.Request.Method == http.MethodPost && status == http.StatusCreated:
		action, id = audit.ActionTokenCreate, path.Base(c.Writer.Header().Get("Location"))
	case c.Request.Method == http.MethodDelete && status == http.StatusNoContent:
		action, id = audit.ActionTokenRevoke, c.Param("id")
	default:
		return
	}

	var owner string
	if p, ok := kitauth.FromContext(c.Request.Context()); ok {
		owner = p.Subject
	}

	if name := c.Param("name"); name != "" {
		owner, _ = tokens.ServiceOwner(name)
	}

	s.record(c.Request, audit.Entry{
		Action: action, TargetType: audit.TargetToken, TargetID: id,
		Details: map[string]any{"owner": owner},
	})
}
