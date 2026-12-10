package config

// Fixture values that several tests of this package share.
const (
	envDatabaseURL     = "DATABASE_URL"
	envOIDCIssuer      = "OIDC_ISSUER"
	envOIDCClientID    = "OIDC_CLIENT_ID"
	envDiscoverySecret = "SERVICE_DISCOVERY_SECRET"
	envServiceURL      = "SERVICE_URL"
	clientAPI          = "api"
	testDSN            = "postgres://units@localhost/units"
	testIssuer         = "https://idp.example"
)
