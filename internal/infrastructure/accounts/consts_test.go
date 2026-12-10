package accounts

// Fixture values that several tests of this package share.
const (
	claimGroups = "groups"
	claimExp    = "exp"
	claimSub    = "sub"
	testEmail   = "j@example.com"
)

// serviceOwnerPrefix starts the owner, and the username, of a service
// account (tmd-kit tokens.ServiceOwner).
const serviceOwnerPrefix = "service:"
