// Package domain holds the entities, their errors and the rules that need no
// database. It imports no other package of the module.
//
// The entities are also the rows of the database tables: the db tags name the
// columns, which pgx scans rows into by name, and fields tagged "-" are loaded
// by the stores with separate queries.
package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// User is an account.
type User struct {
	ID       uint   `db:"id"`
	Username string `db:"username"`
	// PasswordHash is empty for accounts that can only sign in via SSO.
	PasswordHash string `db:"password_hash"`
	IsAdmin      bool   `db:"is_admin"`
	// OIDCIssuer and OIDCSubject link the account to an SSO identity; both
	// are nil for local accounts. Accounts are looked up by subject alone,
	// which identifies the user at the provider for good, unlike the
	// username or email claims; the issuer is the one the account was first
	// seen from.
	OIDCIssuer  *string `db:"oidc_issuer"`
	OIDCSubject *string `db:"oidc_subject"`
	// Groups are the SSO account's groups at the provider as of their last
	// sign-in; local accounts have none.
	Groups    []Group   `db:"-"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

// Group is a group at the SSO provider. Groups are created the first time a
// member signs in and kept when their last member leaves.
type Group struct {
	ID    uint   `db:"id"`
	Name  string `db:"name"`
	Users []User `db:"-"`
	// Units are the units assigned to the group.
	Units     []Unit    `db:"-"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

// UserGroup is a membership, of User.Groups and Group.Users. Its foreign keys
// cascade, so memberships go when either side is deleted.
type UserGroup struct {
	UserID  uint   `db:"user_id"`
	User    *User  `db:"-"`
	GroupID uint   `db:"group_id"`
	Group   *Group `db:"-"`
}

// UnitGroup assigns a unit to a group, of Unit.Groups and Group.Units. Its
// foreign keys cascade, so assignments go when either side is deleted.
type UnitGroup struct {
	UnitID  uuid.UUID `db:"unit_id"`
	Unit    *Unit     `db:"-"`
	GroupID uint      `db:"group_id"`
	Group   *Group    `db:"-"`
}

// SSO reports whether the account is linked to an SSO identity.
func (u *User) SSO() bool { return u.OIDCSubject != nil }

// HasPassword reports whether the account can sign in with a password.
func (u *User) HasPassword() bool { return u.PasswordHash != "" }

// Session is a server-side login session backing an access token (a JWT
// whose "jti" is the session ID). Only the SHA-256 hash of the ID is stored,
// so a database leak does not expose live sessions.
type Session struct {
	ID        uint      `db:"id"`
	TokenHash string    `db:"token_hash"`
	UserID    uint      `db:"user_id"`
	User      User      `db:"-"`
	ExpiresAt time.Time `db:"expires_at"`
	// APIToken marks sessions an administrator issued (see
	// auth.Service.CreateToken) rather than sign-ins; only those have a Name.
	APIToken  bool      `db:"api_token"`
	Name      string    `db:"name"`
	CreatedAt time.Time `db:"created_at"`
}

// Unit is a tracked unit. Its last known position is optional: the Position
// columns are either all set (Height, Accuracy, Speed and Course may still be
// nil) or all nil.
type Unit struct {
	ID   uuid.UUID `db:"id"`
	Name string    `db:"name"`
	// Latitude and Longitude are WGS 84 degrees, Height is meters.
	// Accuracy is the horizontal accuracy radius in meters, Speed is meters
	// per second and Course is degrees clockwise from true north.
	Latitude          *float64   `db:"latitude"`
	Longitude         *float64   `db:"longitude"`
	Height            *float64   `db:"height"`
	Accuracy          *float64   `db:"accuracy"`
	Speed             *float64   `db:"speed"`
	Course            *float64   `db:"course"`
	PositionTimestamp *time.Time `db:"position_timestamp"`
	// Status is the unit's FMS status (0 to 9), nil when unknown;
	// StatusTimestamp is when it was reported and is set exactly when Status
	// is.
	Status          *int       `db:"status"`
	StatusTimestamp *time.Time `db:"status_timestamp"`
	// Symbol is nil when the unit has no tactical symbol.
	Symbol *UnitSymbol `db:"symbol"`
	// TacticalName is nil when the unit has no tactical name.
	TacticalName *TacticalName `db:"tactical_name"`
	// Attributes are freely defined, typed key/value pairs, in the order
	// they were given; nil when the unit has none.
	Attributes []UnitAttribute `db:"attributes"`
	CreatedAt  time.Time       `db:"created_at"`
	UpdatedAt  time.Time       `db:"updated_at"`
	// CreatedByID and UpdatedByID become nil when that user is deleted.
	CreatedByID *uint `db:"created_by_id"`
	CreatedBy   *User `db:"-"`
	UpdatedByID *uint `db:"updated_by_id"`
	UpdatedBy   *User `db:"-"`
	// SyncRemoteID is set for units mirrored from another instance (see
	// internal/infrastructure/remotesync); only sync changes those. It
	// becomes nil, turning the unit into an ordinary local one, when the
	// remote is deleted.
	SyncRemoteID *uuid.UUID  `db:"sync_remote_id"`
	SyncRemote   *SyncRemote `db:"-"`
	// Groups are the groups the unit is assigned to, by name.
	Groups []Group `db:"-"`
	// StatusRequests are the unit's latest FMS 0, 5 and 9 reports, at most
	// one per code, by code.
	StatusRequests []UnitStatusRequest `db:"-"`
}

// UnitStatusRequest is a unit's latest report of an FMS status that asks for
// attention (0, 5, 9) instead of changing its status. It waits until someone
// acknowledges it; a new report of the same code replaces it and makes it
// pending again.
type UnitStatusRequest struct {
	UnitID    uuid.UUID `db:"unit_id"`
	Code      int       `db:"code"`
	Timestamp time.Time `db:"timestamp"`
	// AcknowledgedAt and AcknowledgedBy (a username, kept when the account
	// is deleted) are nil while the request is pending.
	AcknowledgedAt *time.Time `db:"acknowledged_at"`
	AcknowledgedBy *string    `db:"acknowledged_by"`
}

// UnitSymbol describes a tactical symbol (DV 102) as the component IDs of the
// @taktische-zeichen/core library, which renders it in the web UI. Empty
// fields are left out of the symbol. It is stored and served as JSON.
type UnitSymbol struct {
	Grundzeichen     string `json:"grundzeichen,omitempty"`
	Organisation     string `json:"organisation,omitempty"`
	Fachaufgabe      string `json:"fachaufgabe,omitempty"`
	Einheit          string `json:"einheit,omitempty"`
	Verwaltungsstufe string `json:"verwaltungsstufe,omitempty"`
	Funktion         string `json:"funktion,omitempty"`
	Symbol           string `json:"symbol,omitempty"`
}

// Fields returns pointers to all components, for validation.
func (s *UnitSymbol) Fields() []*string {
	return []*string{
		&s.Grundzeichen, &s.Organisation, &s.Fachaufgabe, &s.Einheit,
		&s.Verwaltungsstufe, &s.Funktion, &s.Symbol,
	}
}

// TacticalName is a unit's radio call sign, e.g. "Rotkreuz Musterstadt
// 12/83-1", split into its parts. Empty parts are left out. It is stored and
// served as JSON.
type TacticalName struct {
	Organisation        string `json:"organisation,omitempty"`
	RegionalAssociation string `json:"regionalAssociation,omitempty"`
	LocalAssociation    string `json:"localAssociation,omitempty"`
	Function            string `json:"function,omitempty"`
	Number              string `json:"number,omitempty"`
}

// Fields returns pointers to all parts, for validation.
func (n *TacticalName) Fields() []*string {
	return []*string{
		&n.Organisation, &n.RegionalAssociation, &n.LocalAssociation, &n.Function, &n.Number,
	}
}

// UnitAttribute is one freely defined attribute of a unit. Value is the
// JSON value matching Type (see units.AttributeType): a string for text,
// date and url, a number for number and a boolean for boolean. It is stored
// and served as JSON.
type UnitAttribute struct {
	Key   string          `json:"key"`
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}

// HasPosition reports whether the unit's position is known.
func (u *Unit) HasPosition() bool { return u.Latitude != nil && u.Longitude != nil }

// UnitPosition is one entry of a unit's position history. An entry is added
// whenever a unit's position is set or changes; the history is deleted with
// the unit.
type UnitPosition struct {
	ID     uint      `db:"id"`
	UnitID uuid.UUID `db:"unit_id"`
	Unit   *Unit     `db:"-"`
	// Latitude and Longitude are WGS 84 degrees, Height is meters.
	// Accuracy is the horizontal accuracy radius in meters, Speed is meters
	// per second and Course is degrees clockwise from true north.
	Latitude  float64  `db:"latitude"`
	Longitude float64  `db:"longitude"`
	Height    *float64 `db:"height"`
	Accuracy  *float64 `db:"accuracy"`
	Speed     *float64 `db:"speed"`
	Course    *float64 `db:"course"`
	// Timestamp is when the position was measured.
	Timestamp time.Time `db:"timestamp"`
	CreatedAt time.Time `db:"created_at"`
	// RecordedByID becomes nil when that user is deleted.
	RecordedByID *uint `db:"recorded_by_id"`
	RecordedBy   *User `db:"-"`
}

// UnitAlarm is an alarm sent to a unit, e.g. by a dispatch system. Alarms
// are a history: they are never acknowledged, and are deleted with the unit.
// An alarm with a ReferenceID is unique per unit by it (a partial unique index),
// so sending it again updates it instead of adding another.
type UnitAlarm struct {
	ID     uuid.UUID `db:"id"`
	UnitID uuid.UUID `db:"unit_id"`
	Unit   *Unit     `db:"-"`
	// Latitude and Longitude (WGS 84 degrees) are where the unit is alarmed to.
	Latitude  float64 `db:"latitude"`
	Longitude float64 `db:"longitude"`
	Title     string  `db:"title"`
	// Address, Details and ReferenceID are nil when not given. ReferenceID is
	// the sender's own ID of the alarm, e.g. its incident number.
	Address     *string `db:"address"`
	Details     *string `db:"details"`
	ReferenceID *string `db:"reference_id"`
	// Timestamp is when the alarm was raised.
	Timestamp time.Time `db:"timestamp"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
	// CreatedByID and UpdatedByID become nil when that user is deleted.
	CreatedByID *uint `db:"created_by_id"`
	CreatedBy   *User `db:"-"`
	UpdatedByID *uint `db:"updated_by_id"`
	UpdatedBy   *User `db:"-"`
}

// AuditLog is one entry of the audit log: who did what to which record, and
// from where. Entries are never changed; old ones may be deleted after the
// retention period (see audit.Service.Cleanup).
type AuditLog struct {
	ID        uint      `db:"id"`
	CreatedAt time.Time `db:"created_at"`
	// ActorID becomes nil when that user is deleted; ActorName keeps their
	// username as of the action. Both are unset for anonymous actions, except
	// that a failed sign-in keeps the username that was tried.
	ActorID   *uint  `db:"actor_id"`
	Actor     *User  `db:"-"`
	ActorName string `db:"actor_name"`
	Action    string `db:"action"`
	// TargetType, TargetID and TargetName identify the record acted on, e.g.
	// "unit", its UUID and its name at the time. They are empty for actions
	// without one.
	TargetType string `db:"target_type"`
	TargetID   string `db:"target_id"`
	TargetName string `db:"target_name"`
	// Details holds action-specific values, e.g. which fields changed.
	Details    map[string]any `db:"details"`
	RemoteAddr string         `db:"remote_addr"`
}

// Setting is one instance-wide setting that administrators change in the web
// UI, stored by key (see Settings).
type Setting struct {
	Key       string    `db:"key"`
	Value     string    `db:"value"`
	UpdatedAt time.Time `db:"updated_at"`
}

// APIKey lets another program, typically another instance syncing from this
// one (see internal/infrastructure/remotesync), act as a user by signing
// its own short-lived RS256 JWTs: the JWT's "kid" header is the key's ID,
// and its signature is checked against PublicKeyPEM. Only the public key is stored.
type APIKey struct {
	ID     uuid.UUID `db:"id"`
	UserID uint      `db:"user_id"`
	User   User      `db:"-"`
	Name   string    `db:"name"`
	// PublicKeyPEM is a PEM-encoded PKIX RSA public key.
	PublicKeyPEM string     `db:"public_key_pem"`
	CreatedAt    time.Time  `db:"created_at"`
	LastUsedAt   *time.Time `db:"last_used_at"`
}

// SyncRemote is another instance whose units this one mirrors (see
// internal/infrastructure/remotesync). It authenticates there with this
// server's own key pair and UUID, registered as an API key on the remote.
type SyncRemote struct {
	ID   uuid.UUID `db:"id"`
	Name string    `db:"name"`
	// BaseURL is the remote's public URL, without the /api path.
	BaseURL         string `db:"base_url"`
	PollIntervalSec int    `db:"poll_interval_sec"`
	Enabled         bool   `db:"enabled"`
	// LastSyncAt, LastSyncStatus ("ok" or "error") and LastSyncError describe
	// the most recent full sync pass; LastSyncAt is nil before the first.
	LastSyncAt     *time.Time `db:"last_sync_at"`
	LastSyncStatus string     `db:"last_sync_status"`
	LastSyncError  string     `db:"last_sync_error"`
	CreatedAt      time.Time  `db:"created_at"`
	UpdatedAt      time.Time  `db:"updated_at"`
}
