package config

// Fixture values that several tests of this package share.
const (
	envAccessTokenAudience = "OIDC_ACCESS_TOKEN_AUDIENCE" //nolint:gosec // G101: a variable name, not a credential
	envDiscoverySecret     = "SERVICE_DISCOVERY_SECRET"
	clientAPI              = "api"
	envServiceURL          = "SERVICE_URL"
)
