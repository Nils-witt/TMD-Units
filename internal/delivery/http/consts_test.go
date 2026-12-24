package http

// Fixture values that several tests of this package share.
const (
	mePath               = "/api/auth/me"
	usersPath            = "/api/users"
	tokensPath           = "/api/tokens"
	allowedOrigin        = "https://maps.example"
	unitsPath            = "/api/units"
	peerAddr             = "10.0.0.1:1234"
	clientIP             = "198.51.100.1"
	headerAcceptEncoding = "Accept-Encoding"
	unitAlpha            = "Alpha"
	headerForwardedFor   = "X-Forwarded-For"
	bodyNotFound         = `"not found"`
)
