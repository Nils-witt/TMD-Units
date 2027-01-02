import type { TaktischesZeichen } from '@taktische-zeichen/core';

export interface User {
  id: number;
  username: string;
  isAdmin: boolean;
  /** A notification receiver: a service account that may only follow the stream of notifications. */
  notificationsOnly: boolean;
  /** Linked to an SSO identity. */
  sso: boolean;
  /** The administrator role is synced from the SSO provider's groups. */
  adminManaged: boolean;
  /** The SSO provider's groups as of the last sign-in, by name; empty for local accounts. */
  groups: GroupRef[];
  createdAt: string;
  updatedAt: string;
}

/** GET /ui-config: the OpenID provider the UI signs in at. */
export interface UIConfig {
  oidc: {
    issuer: string;
    clientId: string;
    /** Space-separated. */
    scope: string;
  };
}

export interface UpdateUserInput {
  isAdmin: boolean;
}

/** Whose API tokens a request manages: the signed-in user's own, or a
 * service account's (members of ADMIN_GROUP only). */
export type TokenOwner = { kind: 'self' } | { kind: 'service'; name: string };

/** Body of POST /api/tokens and /api/service-accounts/{name}/tokens. */
export interface CreateTokenInput {
  /** Identifies the token, e.g. the device using it; 1 to 200 characters. */
  name: string;
  /** RFC 3339; null for as long as the server allows. */
  expires_at: string | null;
}

/** A static API token (tmd-kit tokens); its secret is not kept. */
export interface ApiToken {
  id: string;
  name: string;
  /** The OIDC subject of a user, or "service:<name>". */
  owner: string;
  owner_kind: 'user' | 'service';
  /** The secret's last characters, to tell tokens apart. */
  hint: string;
  created_by: string;
  created_at: string;
  /** Null never expires. */
  expires_at: string | null;
  last_used_at: string | null;
}

/** GET /api/tokens: the caller's tokens, and what applies to a new one. */
export interface ApiTokenList {
  tokens: ApiToken[];
  /** How long a new token may be valid; null without a limit. */
  max_lifetime_seconds: number | null;
  /** The sign-in at the provider is too long ago to create a token. */
  login_required: boolean;
}

/** A just-created token: the only time its secret is returned. */
export interface CreatedApiToken extends ApiToken {
  /** Sent as `Authorization: Bearer <token>`. */
  token: string;
}

/** A public key another program, typically another instance syncing from this
 * one, signs its own short-lived JWTs with to act as the user. */
export interface ApiKey {
  /** The JWT "kid"; for another instance, its server UUID. */
  id: string;
  name: string;
  publicKeyPem: string;
  createdAt: string;
  /** Null until first used. */
  lastUsedAt: string | null;
}

export interface CreateApiKeyInput {
  id: string;
  name: string;
  publicKeyPem: string;
}

/** What another instance needs to let this one sync from it (GET /api/sync/identity). */
export interface SyncIdentity {
  serverUuid: string;
  publicKeyPem: string;
}

export type SyncStatus = '' | 'ok' | 'error';

/** Another instance whose units this one mirrors. */
export interface SyncRemote {
  id: string;
  name: string;
  /** The remote's URL, without /api. */
  baseUrl: string;
  pollIntervalSec: number;
  enabled: boolean;
  /** Null before the first full sync. */
  lastSyncAt: string | null;
  lastSyncStatus: SyncStatus;
  lastSyncError: string;
  createdAt: string;
  updatedAt: string;
}

export interface SyncRemoteInput {
  name: string;
  baseUrl: string;
  /** 10 seconds to 24 hours. */
  pollIntervalSec: number;
  enabled: boolean;
}

export interface SyncLogEntry {
  time: string;
  level: 'info' | 'error';
  message: string;
}

/** A user referenced by a record; the record keeps null once they're deleted. */
export interface InstanceInfo {
  /** Name of this deployment; absent when not configured. */
  name?: string;
}

/** Instance-wide settings (GET/PUT /api/settings); empty values mean the default. */
export interface Settings {
  /** MapLibre style JSON the map loads; empty uses OpenStreetMap. */
  mapStyleUrl: string;
}

/** GET /api/version: tmd-kit's build information. */
export interface VersionInfo {
  /** The release tag, or "dev" for untagged builds. */
  version?: string;
  commit: string;
}

export interface GroupRef {
  id: number;
  name: string;
}

/** A group at the SSO provider, created when a member first signs in. */
export interface Group {
  id: number;
  name: string;
  /** By username; empty once the last member has left. */
  members: UserRef[];
  /** The units assigned to the group, by name. */
  units: UnitRef[];
  createdAt: string;
  updatedAt: string;
}

export interface UserRef {
  id: number;
  username: string;
}

export interface UnitRef {
  id: string;
  name: string;
}

export interface Position {
  /** WGS 84 degrees. */
  lat: number;
  lon: number;
  /** Meters; null when unknown. */
  height: number | null;
  /** Horizontal accuracy radius in meters; null when unknown. */
  accuracy: number | null;
  /** Speed over ground in meters per second; null when unknown. */
  speed: number | null;
  /** Course over ground in degrees clockwise from true north; null when unknown. */
  course: number | null;
  /** When the position was measured. */
  timestamp: string;
}

/** One entry of a unit's position history (GET /api/units/{id}/positions). */
export interface PositionHistoryEntry extends Position {
  /** When the entry was recorded. */
  recordedAt: string;
  /** Who set the position; null once that user is deleted. */
  recordedBy: UserRef | null;
}

/** A tactical symbol (DV 102), as component IDs of @taktische-zeichen/core. */
export type UnitSymbol = Pick<
  TaktischesZeichen,
  | 'grundzeichen'
  | 'organisation'
  | 'fachaufgabe'
  | 'einheit'
  | 'verwaltungsstufe'
  | 'funktion'
  | 'symbol'
>;

/** A radio call sign split into its parts, e.g. "Rotkreuz Musterstadt 12/83-1". */
export interface TacticalName {
  organisation?: string;
  regionalAssociation?: string;
  localAssociation?: string;
  function?: string;
  number?: string;
}

/** The type of a unit attribute's value. */
export type UnitAttributeType = 'text' | 'number' | 'boolean' | 'date' | 'url';

/** A freely defined attribute of a unit; `value` matches `type`. Dates are
 * YYYY-MM-DD, URLs absolute http(s). */
export type UnitAttribute =
  | { key: string; type: 'text'; value: string }
  | { key: string; type: 'number'; value: number }
  | { key: string; type: 'boolean'; value: boolean }
  | { key: string; type: 'date'; value: string }
  | { key: string; type: 'url'; value: string };

/** A unit's FMS status: 0 to 9, see `fmsStatusColor`. */
export interface UnitStatus {
  code: number;
  /** When the status was reported. */
  timestamp: string;
}

/** A unit's latest report of FMS 0, 5 or 9: these ask for attention and
 * leave its status alone. Pending while `acknowledgedAt` is null. */
export interface UnitStatusRequest {
  code: number;
  timestamp: string;
  acknowledgedAt: string | null;
  /** The username of whoever acknowledged it. */
  acknowledgedBy: string | null;
}

export interface Unit {
  id: string;
  name: string;
  position: Position | null;
  /** The FMS status; null when unknown. */
  status: UnitStatus | null;
  symbol: UnitSymbol | null;
  tacticalName: TacticalName | null;
  /** The unit's free attributes, in their order. */
  attributes: UnitAttribute[];
  createdAt: string;
  updatedAt: string;
  createdBy: UserRef | null;
  updatedBy: UserRef | null;
  /** The instance the unit is mirrored from, where alone it can be changed;
   * null for local units. */
  syncedFrom: SyncRemoteRef | null;
  /** The groups the unit is assigned to, by name. */
  groups: GroupRef[];
  /** One per request code at most, by code. */
  requests: UnitStatusRequest[];
}

export interface SyncRemoteRef {
  id: string;
  name: string;
}

/** The body of PUT /api/units/{id}/position. Omitting `timestamp` means
 * "now". */
export type PositionInput = Omit<Position, 'timestamp'> & { timestamp?: string };

/** A unit's editable fields; the position is set separately (see
 * PositionInput). */
export interface UnitInput {
  name: string;
  /** Null clears the symbol. */
  symbol: UnitSymbol | null;
  /** Null clears the tactical name. */
  tacticalName: TacticalName | null;
  /** Replaces the unit's attributes; empty clears them. */
  attributes: UnitAttribute[];
  /** Replaces the unit's groups; omitted keeps them. Only administrators may
   * send it. */
  groupIds?: number[];
}

/** The result of a CSV import (POST /api/units/csv). */
export interface UnitImportResult {
  created: number;
  updated: number;
  unchanged: number;
}

/** A tracking app's key for one unit (GET /api/units/{id}/tracking-keys). */
export interface TrackingKey {
  id: string;
  unitId: string;
  label: string;
  createdAt: string;
  lastUsedAt: string | null;
  /** The creator's username; reports act as this user. Null once deleted. */
  createdBy: string | null;
}

/** A just-created key: `key` is returned only this once. */
export interface CreatedTrackingKey extends TrackingKey {
  key: string;
}

export type NotificationKind = 'alarm' | 'mission_update' | 'mission_abort';

/** A part of a mission that an update changed; `type` is the title. */
export type NotificationField = 'type' | 'address' | 'position' | 'details';

/** What a unit was told about a mission (POST /api/units/{id}/notifications),
 * e.g. by a dispatch system. Notifications are a history; resending one
 * updates it. */
export interface UnitNotification {
  id: string;
  unitId: string;
  kind: NotificationKind;
  /** Both null when not given. */
  lat: number | null;
  lon: number | null;
  /** The mission's type. */
  title: string | null;
  address: string | null;
  details: string | null;
  /** The sender's own ID of the mission, e.g. its incident number. */
  referenceId: string | null;
  /** What a mission_update changed; empty for other kinds. */
  changed: NotificationField[];
  /** When the alarm was raised, or the mission changed. */
  timestamp: string;
  createdAt: string;
  updatedAt: string;
  /** Null once that user is deleted. */
  createdBy: UserRef | null;
  updatedBy: UserRef | null;
}

/** A message on the unit event stream (GET /api/units/events). For
 * notification, id is the notified unit's. */
export type UnitEvent =
  | { type: 'created' | 'updated'; id: string; unit: Unit }
  | { type: 'deleted'; id: string }
  | { type: 'notification'; id: string; notification: UnitNotification };

export const AUDIT_ACTIONS = [
  'auth.login',
  'auth.login_failed',
  'auth.logout',
  'user.create',
  'user.update',
  'user.delete',
  'token.create',
  'token.revoke',
  'api_key.create',
  'api_key.delete',
  'sync_remote.create',
  'sync_remote.update',
  'sync_remote.delete',
  'sync_remote.trigger',
  'unit.create',
  'unit.update',
  'unit.delete',
  'unit.request_ack',
  'unit.notification_create',
  'unit.notification_update',
  'unit.alarm_create',
  'unit.alarm_update',
  'tracking_key.create',
  'tracking_key.delete',
  'settings.update',
] as const;

export type AuditAction = (typeof AUDIT_ACTIONS)[number];

/** One entry of the audit log (GET /api/audit-log). */
export interface AuditLogEntry {
  id: number;
  createdAt: string;
  action: AuditAction;
  /** Null for anonymous requests and once the user is deleted. */
  actor: UserRef | null;
  /** The actor's username at the time; for a failed sign-in, the one tried. */
  actorName: string;
  /** Empty for sign-ins and sign-outs. */
  targetType: '' | 'user' | 'token' | 'unit' | 'api_key' | 'sync_remote' | 'tracking_key';
  targetId: string;
  targetName: string;
  /** Action-specific values, e.g. `changed` for unit updates. */
  details: Record<string, unknown>;
  remoteAddr: string;
}

export interface AuditLogQuery {
  action?: AuditAction;
  /** Only entries older than the one with this ID, to load the next page. */
  before?: number;
  limit?: number;
}
