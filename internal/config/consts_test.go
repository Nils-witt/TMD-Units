package config

// Fixture values that several tests of this package share.
const (
	envAccessTokenAudience = "OIDC_ACCESS_TOKEN_AUDIENCE" //nolint:gosec // G101: a variable name, not a credential
	envDatabaseURL         = "DATABASE_URL"
	envDiscoverySecret     = "SERVICE_DISCOVERY_SECRET"
	envServiceURL          = "SERVICE_URL"
	clientAPI              = "api"
	testDSN                = "postgres://units@localhost/units"
	testIssuer             = "https://idp.example"
)
