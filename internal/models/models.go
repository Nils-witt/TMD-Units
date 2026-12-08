// Package models holds the GORM models of the database tables.
package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// User is an account.
type User struct {
	ID       uint   `gorm:"primaryKey"`
	Username string `gorm:"uniqueIndex;not null"`
	// PasswordHash is empty for accounts that can only sign in via SSO.
	PasswordHash string `gorm:"not null"`
	IsAdmin      bool   `gorm:"not null;default:false"`
	// OIDCIssuer and OIDCSubject link the account to an SSO identity; both
	// are nil for local accounts. Accounts are looked up by subject alone,
	// which identifies the user at the provider for good, unlike the
	// username or email claims; the issuer is the one the account was first
	// seen from. The column
	// names are explicit because GORM would otherwise derive o_id_c_issuer.
	OIDCIssuer  *string `gorm:"column:oidc_issuer;uniqueIndex:idx_users_oidc_identity"`
	OIDCSubject *string `gorm:"column:oidc_subject;uniqueIndex:idx_users_oidc_identity"`
	// Groups are the SSO account's groups at the provider as of their last
	// sign-in; local accounts have none.
	Groups    []Group `gorm:"many2many:user_groups"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Group is a group at the SSO provider. Groups are created the first time a
// member signs in and kept when their last member leaves.
type Group struct {
	ID    uint   `gorm:"primaryKey"`
	Name  string `gorm:"uniqueIndex;not null"`
	Users []User `gorm:"many2many:user_groups"`
	// Units are the units assigned to the group.
	Units     []Unit `gorm:"many2many:unit_groups"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// UserGroup is a membership. It is the explicit join table of User.Groups
// (see database.Connect), so memberships go when either side is deleted.
type UserGroup struct {
	UserID  uint   `gorm:"primaryKey"`
	User    *User  `gorm:"constraint:OnDelete:CASCADE"`
	GroupID uint   `gorm:"primaryKey;index"`
	Group   *Group `gorm:"constraint:OnDelete:CASCADE"`
}

// UnitGroup assigns a unit to a group. It is the explicit join table of
// Unit.Groups (see database.Connect), so assignments go when either side is
// deleted.
type UnitGroup struct {
	UnitID  uuid.UUID `gorm:"type:uuid;primaryKey"`
	Unit    *Unit     `gorm:"constraint:OnDelete:CASCADE"`
	GroupID uint      `gorm:"primaryKey;index"`
	Group   *Group    `gorm:"constraint:OnDelete:CASCADE"`
}

// SSO reports whether the account is linked to an SSO identity.
func (u *User) SSO() bool { return u.OIDCSubject != nil }

// HasPassword reports whether the account can sign in with a password.
func (u *User) HasPassword() bool { return u.PasswordHash != "" }

// Session is a server-side login session backing an access token (a JWT
// whose "jti" is the session ID). Only the SHA-256 hash of the ID is stored,
// so a database leak does not expose live sessions.
type Session struct {
	ID        uint      `gorm:"primaryKey"`
	TokenHash string    `gorm:"uniqueIndex;not null"`
	UserID    uint      `gorm:"index;not null"`
	User      User      `gorm:"constraint:OnDelete:CASCADE"`
	ExpiresAt time.Time `gorm:"index;not null"`
	// APIToken marks sessions an administrator issued (see
	// auth.Service.CreateToken) rather than sign-ins; only those have a Name.
	APIToken  bool   `gorm:"not null;default:false"`
	Name      string `gorm:"not null;default:''"`
	CreatedAt time.Time
}

// Unit is a tracked unit. Its last known position is optional: the Position
// columns are either all set (Height, Accuracy, Speed and Course may still be
// nil) or all nil.
type Unit struct {
	ID   uuid.UUID `gorm:"type:uuid;primaryKey"`
	Name string    `gorm:"uniqueIndex;not null"`
	// Latitude and Longitude are WGS 84 degrees, Height is meters.
	// Accuracy is the horizontal accuracy radius in meters, Speed is meters
	// per second and Course is degrees clockwise from true north.
	Latitude          *float64 `gorm:"type:double precision"`
	Longitude         *float64 `gorm:"type:double precision"`
	Height            *float64 `gorm:"type:double precision"`
	Accuracy          *float64 `gorm:"type:double precision"`
	Speed             *float64 `gorm:"type:double precision"`
	Course            *float64 `gorm:"type:double precision"`
	PositionTimestamp *time.Time
	// Status is the unit's FMS status (0 to 9), nil when unknown;
	// StatusTimestamp is when it was reported and is set exactly when Status
	// is.
	Status          *int `gorm:"type:smallint"`
	StatusTimestamp *time.Time
	// Symbol is nil when the unit has no tactical symbol.
	Symbol *UnitSymbol `gorm:"serializer:json;type:jsonb"`
	// TacticalName is nil when the unit has no tactical name.
	TacticalName *TacticalName `gorm:"serializer:json;type:jsonb"`
	// Attributes are freely defined, typed key/value pairs, in the order
	// they were given; nil when the unit has none.
	Attributes []UnitAttribute `gorm:"serializer:json;type:jsonb"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// CreatedByID and UpdatedByID become nil when that user is deleted.
	CreatedByID *uint
	CreatedBy   *User `gorm:"constraint:OnDelete:SET NULL"`
	UpdatedByID *uint
	UpdatedBy   *User `gorm:"constraint:OnDelete:SET NULL"`
	// SyncRemoteID is set for units mirrored from another instance (see
	// internal/sync); only sync changes those. It becomes nil, turning the
	// unit into an ordinary local one, when the remote is deleted.
	SyncRemoteID *uuid.UUID  `gorm:"type:uuid;index"`
	SyncRemote   *SyncRemote `gorm:"constraint:OnDelete:SET NULL"`
	// Groups are the groups the unit is assigned to, by name.
	Groups []Group `gorm:"many2many:unit_groups"`
	// StatusRequests are the unit's latest FMS 0, 5 and 9 reports, at most
	// one per code, by code.
	StatusRequests []UnitStatusRequest `gorm:"constraint:OnDelete:CASCADE"`
}

// UnitStatusRequest is a unit's latest report of an FMS status that asks for
// attention (0, 5, 9) instead of changing its status. It waits until someone
// acknowledges it; a new report of the same code replaces it and makes it
// pending again.
type UnitStatusRequest struct {
	UnitID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	Code      int       `gorm:"type:smallint;primaryKey"`
	Timestamp time.Time `gorm:"not null"`
	// AcknowledgedAt and AcknowledgedBy (a username, kept when the account
	// is deleted) are nil while the request is pending.
	AcknowledgedAt *time.Time
	AcknowledgedBy *string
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
	ID     uint      `gorm:"primaryKey"`
	UnitID uuid.UUID `gorm:"type:uuid;not null;index:idx_unit_positions_unit_timestamp,priority:1"`
	Unit   *Unit     `gorm:"constraint:OnDelete:CASCADE"`
	// Latitude and Longitude are WGS 84 degrees, Height is meters.
	// Accuracy is the horizontal accuracy radius in meters, Speed is meters
	// per second and Course is degrees clockwise from true north.
	Latitude  float64  `gorm:"type:double precision;not null"`
	Longitude float64  `gorm:"type:double precision;not null"`
	Height    *float64 `gorm:"type:double precision"`
	Accuracy  *float64 `gorm:"type:double precision"`
	Speed     *float64 `gorm:"type:double precision"`
	Course    *float64 `gorm:"type:double precision"`
	// Timestamp is when the position was measured.
	Timestamp time.Time `gorm:"not null;index:idx_unit_positions_unit_timestamp,priority:2,sort:desc"`
	CreatedAt time.Time
	// RecordedByID becomes nil when that user is deleted.
	RecordedByID *uint
	RecordedBy   *User `gorm:"constraint:OnDelete:SET NULL"`
}

// UnitAlarm is an alarm sent to a unit, e.g. by a dispatch system. Alarms
// are a history: they are never acknowledged, and are deleted with the unit.
// An alarm with a ReferenceID is unique per unit by it (see database.Connect),
// so sending it again updates it instead of adding another.
type UnitAlarm struct {
	ID     uuid.UUID `gorm:"type:uuid;primaryKey"`
	UnitID uuid.UUID `gorm:"type:uuid;not null;index:idx_unit_alarms_unit_timestamp,priority:1"`
	Unit   *Unit     `gorm:"constraint:OnDelete:CASCADE"`
	// Latitude and Longitude (WGS 84 degrees) are where the unit is alarmed to.
	Latitude  float64 `gorm:"type:double precision;not null"`
	Longitude float64 `gorm:"type:double precision;not null"`
	Title     string  `gorm:"not null"`
	// Address, Details and ReferenceID are nil when not given. ReferenceID is
	// the sender's own ID of the alarm, e.g. its incident number.
	Address     *string
	Details     *string
	ReferenceID *string
	// Timestamp is when the alarm was raised.
	Timestamp time.Time `gorm:"not null;index:idx_unit_alarms_unit_timestamp,priority:2,sort:desc"`
	CreatedAt time.Time
	UpdatedAt time.Time
	// CreatedByID and UpdatedByID become nil when that user is deleted.
	CreatedByID *uint
	CreatedBy   *User `gorm:"constraint:OnDelete:SET NULL"`
	UpdatedByID *uint
	UpdatedBy   *User `gorm:"constraint:OnDelete:SET NULL"`
}

// AuditLog is one entry of the audit log: who did what to which record, and
// from where. Entries are never changed; old ones may be deleted after the
// retention period (see audit.Service.Cleanup).
type AuditLog struct {
	ID        uint      `gorm:"primaryKey"`
	CreatedAt time.Time `gorm:"index"`
	// ActorID becomes nil when that user is deleted; ActorName keeps their
	// username as of the action. Both are unset for anonymous actions, except
	// that a failed sign-in keeps the username that was tried.
	ActorID   *uint  `gorm:"index"`
	Actor     *User  `gorm:"constraint:OnDelete:SET NULL"`
	ActorName string `gorm:"not null;default:''"`
	Action    string `gorm:"not null;index"`
	// TargetType, TargetID and TargetName identify the record acted on, e.g.
	// "unit", its UUID and its name at the time. They are empty for actions
	// without one.
	TargetType string `gorm:"not null;default:'';index:idx_audit_logs_target,priority:1"`
	TargetID   string `gorm:"not null;default:'';index:idx_audit_logs_target,priority:2"`
	TargetName string `gorm:"not null;default:''"`
	// Details holds action-specific values, e.g. which fields changed.
	Details    map[string]any `gorm:"serializer:json;type:jsonb"`
	RemoteAddr string         `gorm:"not null;default:''"`
}

// Setting is one instance-wide setting that administrators change in the web
// UI, stored by key (see settings.Service).
type Setting struct {
	Key       string `gorm:"primaryKey"`
	Value     string `gorm:"not null"`
	UpdatedAt time.Time
}

// APIKey lets another program, typically another instance syncing from this
// one (see internal/sync), act as a user by signing its own short-lived RS256
// JWTs: the JWT's "kid" header is the key's ID, and its signature is checked
// against PublicKeyPEM. Only the public key is stored.
type APIKey struct {
	ID     uuid.UUID `gorm:"type:uuid;primaryKey"`
	UserID uint      `gorm:"index;not null"`
	User   User      `gorm:"constraint:OnDelete:CASCADE"`
	Name   string    `gorm:"not null"`
	// PublicKeyPEM is a PEM-encoded PKIX RSA public key.
	PublicKeyPEM string `gorm:"not null"`
	CreatedAt    time.Time
	LastUsedAt   *time.Time
}

// SyncRemote is another instance whose units this one mirrors (see
// internal/sync). It authenticates there with this server's own key pair and
// UUID, registered as an API key on the remote.
type SyncRemote struct {
	ID   uuid.UUID `gorm:"type:uuid;primaryKey"`
	Name string    `gorm:"not null"`
	// BaseURL is the remote's public URL, without the /api path.
	BaseURL         string `gorm:"not null"`
	PollIntervalSec int    `gorm:"not null"`
	Enabled         bool   `gorm:"not null"`
	// LastSyncAt, LastSyncStatus ("ok" or "error") and LastSyncError describe
	// the most recent full sync pass; LastSyncAt is nil before the first.
	LastSyncAt     *time.Time
	LastSyncStatus string `gorm:"not null;default:''"`
	LastSyncError  string `gorm:"not null;default:''"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
