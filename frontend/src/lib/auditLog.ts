import type { AuditAction, AuditLogEntry } from '../api/types';

export const auditActionLabels: Record<AuditAction, string> = {
  'auth.login': 'Signed in',
  'auth.login_failed': 'Sign-in failed',
  'auth.logout': 'Signed out',
  'user.create': 'User created',
  'user.update': 'User changed',
  'user.delete': 'User deleted',
  'token.create': 'API token created',
  'token.revoke': 'API token revoked',
  'api_key.create': 'API key created',
  'api_key.delete': 'API key deleted',
  'sync_remote.create': 'Sync remote added',
  'sync_remote.update': 'Sync remote changed',
  'sync_remote.delete': 'Sync remote deleted',
  'sync_remote.trigger': 'Sync started',
  'unit.create': 'Unit created',
  'unit.update': 'Unit changed',
  'unit.delete': 'Unit deleted',
  'unit.request_ack': 'Status request acknowledged',
  'unit.notification_create': 'Unit notified',
  'unit.notification_update': 'Unit notification updated',
  'unit.alarm_create': 'Unit alarmed',
  'unit.alarm_update': 'Unit alarm updated',
  'tracking_key.create': 'Tracking key created',
  'tracking_key.delete': 'Tracking key deleted',
  'settings.update': 'Settings changed',
};

export const auditTargetTypeLabels: Record<Exclude<AuditLogEntry['targetType'], ''>, string> = {
  user: 'User',
  token: 'API token',
  unit: 'Unit',
  api_key: 'API key',
  sync_remote: 'Sync remote',
  tracking_key: 'Tracking key',
};

/** Names for the fields in a change's `changed` list; others show as sent. */
export const auditFieldLabels: Partial<Record<string, string>> = {
  name: 'name',
  tacticalName: 'tactical name',
  symbol: 'tactical symbol',
  attributes: 'attributes',
  mapStyleUrl: 'map style',
};

/** Names for sign-in methods; others show as sent. */
export const auditMethodLabels: Partial<Record<string, string>> = {
  oidc: 'SSO',
  password: 'Password',
};
