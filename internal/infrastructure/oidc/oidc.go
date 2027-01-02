// Package oidc verifies the access tokens of the OpenID Connect providers
// this server trusts, which the web UI and API clients present as bearer
// tokens. The web UI signs in at the provider itself (a public client with
// PKCE); this server never sees a password or an authorization code.
package oidc

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// Identity is what a verified access token says about its holder.
type Identity struct {
	Issuer            string
	Subject           string
	PreferredUsername string
	Email             string
	// Groups are the user's groups at the provider, sorted and without
	// duplicates; empty when the token lists none.
	Groups []string
	// IsAdmin is the administrator role granted by the provider's groups,
	// or nil when the admin group is not set or the token lists no groups,
	// and the role stays as it is.
	IsAdmin *bool
	// ReadOnly marks a token of one of OIDC_READONLY_ISSUERS: it may only
	// read.
	ReadOnly bool
	// SID and IssuedAt are what a back-channel logout revokes the token by,
	// with Subject.
	SID      string
	IssuedAt time.Time
	// ExpiresAt is the token's exp.
	ExpiresAt time.Time
	// AuthTime is when the user last entered their credentials at the
	// provider, zero if unknown.
	AuthTime time.Time
}

// parseGroups accepts a list of group names or, as some providers send for
// a single group, one string.
func parseGroups(raw json.RawMessage) ([]string, error) {
	var groups []string
	if err := json.Unmarshal(raw, &groups); err != nil {
		var group string
		if err := json.Unmarshal(raw, &group); err != nil {
			return nil, fmt.Errorf("groups claim is neither a string nor a list of strings: %s", raw)
		}

		groups = []string{group}
	}
	// A JSON null decodes to a nil slice.
	groups = slices.DeleteFunc(groups, func(g string) bool { return g == "" })
	slices.Sort(groups)

	return append([]string{}, slices.Compact(groups)...), nil
}
