// The one place that talks to the Go HTTP API. It owns the request plumbing
// (the access token, JSON bodies, error mapping) and one typed method per
// endpoint, so callers never build URLs or serialize bodies themselves.
//
// Every request carries the session's access token as a Bearer header. On a
// 401 the session is renewed (with the provider's refresh token, see
// ApiClientOptions.refreshSession) and the request retried once; if that is
// not possible the 401 is reported through `onSessionExpired`.

import type {
  ApiKey,
  ApiToken,
  AuditLogEntry,
  AuditLogQuery,
  CreateApiKeyInput,
  CreateTokenInput,
  CreatedApiToken,
  TokenOwner,
  Group,
  InstanceInfo,
  PositionHistoryEntry,
  PositionInput,
  Settings,
  SyncIdentity,
  SyncLogEntry,
  SyncRemote,
  SyncRemoteInput,
  UIConfig,
  Unit,
  UnitNotification,
  TrackingKey,
  CreatedTrackingKey,
  UnitImportResult,
  UnitInput,
  UpdateUserInput,
  User,
  VersionInfo,
} from './types';

/** tmd-kit's token routes for owner. */
function tokensPath(owner: TokenOwner): string {
  return owner.kind === 'self'
    ? '/api/tokens'
    : `/api/service-accounts/${encodeURIComponent(owner.name)}/tokens`;
}

export class ApiError extends Error {
  /** HTTP status of the failed response; 0 if there was none. */
  readonly status: number;

  constructor(message: string, status = 0) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

export interface ApiClientOptions {
  /** The current access token. Read on every request, so a renewed token is
   * picked up without recreating the client. */
  getToken: () => string | null;
  /** Renews the access token after a 401. Resolves true if a new token is
   * in place, false if the session can't be renewed; rejects on a transient
   * failure (offline, the provider unreachable), which leaves the session
   * alone. */
  refreshSession?: () => Promise<boolean>;
  /** Called when the server rejects the session and it can't be renewed. */
  onSessionExpired?: () => void;
}

/** GET /ui-config: the provider the UI signs in at, needed before anyone can
 * sign in. */
export async function fetchUIConfig(): Promise<UIConfig> {
  let res: Response;
  try {
    res = await fetch('/ui-config');
  } catch {
    throw new ApiError('network error');
  }
  if (!res.ok) {
    throw new ApiError(`loading the sign-in settings failed with status ${res.status}`, res.status);
  }
  return (await res.json()) as UIConfig;
}

/** Whether the server takes the browser's client certificate for a sign-in:
 * for the account `user`, for no account it knows, or not at all (no
 * certificate, or no proxy that verifies one). */
export type CertificateProbe =
  { status: 'accepted'; user: User } | { status: 'unknown' } | { status: 'none' };

/** Asks the server who a request without a token comes from. Rejects if it
 * can't tell. */
export async function probeCertificate(): Promise<CertificateProbe> {
  let res: Response;
  try {
    res = await fetch('/api/auth/me', { cache: 'no-store' });
  } catch {
    throw new ApiError('network error');
  }
  if (res.ok) return { status: 'accepted', user: (await res.json()) as User };
  const body = (await res.json().catch(() => null)) as { error?: string } | null;
  if (res.status !== 401) {
    throw new ApiError(body?.error || `request failed with status ${res.status}`, res.status);
  }
  // The server's words for a certificate that names no account
  // (infrastructure/accounts/certificates.go).
  return { status: body?.error === 'unknown client certificate user' ? 'unknown' : 'none' };
}

export class ApiClient {
  private options: ApiClientOptions;

  constructor(options: ApiClientOptions) {
    this.options = options;
  }

  // ---- request plumbing --------------------------------------------------

  private async fetchAuthorized(
    path: string,
    init: RequestInit,
    token: string | null,
  ): Promise<Response> {
    const headers = new Headers(init.headers);
    if (token) headers.set('Authorization', `Bearer ${token}`);
    try {
      return await fetch(path, { ...init, headers });
    } catch {
      throw new ApiError('network error');
    }
  }

  /** After a 401 for a request sent with `sentToken`: whether it is worth
   * retrying, i.e. another request renewed the token meanwhile, or renewing
   * it now succeeds. Rejects if renewing failed transiently. Once the token is
   * gone it isn't: without one, the retry could act as the client
   * certificate's account. */
  private async tokenRenewedSince(sentToken: string | null): Promise<boolean> {
    const current = this.options.getToken();
    if (current !== sentToken) return current !== null;
    return (await this.options.refreshSession?.()) ?? false;
  }

  /** Reports the session of a request refused with `sentToken` as expired,
   * unless it has already ended and another one may have taken its place. */
  private reportExpired(sentToken: string | null) {
    if (this.options.getToken() === sentToken) this.options.onSessionExpired?.();
  }

  /** On a 401 renews the session and retries once. Throws an ApiError
   * carrying the server's `{"error": "..."}` message and the status on any
   * non-OK response. */
  private async request(path: string, init: RequestInit = {}): Promise<Response> {
    let sentToken = this.options.getToken();
    let res = await this.fetchAuthorized(path, init, sentToken);

    if (res.status === 401 && (await this.tokenRenewedSince(sentToken))) {
      sentToken = this.options.getToken();
      res = await this.fetchAuthorized(path, init, sentToken);
    }

    if (!res.ok) {
      if (res.status === 401) this.reportExpired(sentToken);
      // Our handlers answer {"error"}, tmd-kit's routes problem+json.
      const body = (await res.json().catch(() => null)) as {
        error?: string;
        detail?: string;
        title?: string;
      } | null;
      throw new ApiError(
        body?.error || body?.detail || body?.title || `request failed with status ${res.status}`,
        res.status,
      );
    }

    return res;
  }

  private async getJson<T>(path: string): Promise<T> {
    const res = await this.request(path);
    return (await res.json()) as T;
  }

  private sendJson(path: string, method: string, body?: unknown): Promise<Response> {
    return this.request(path, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  }

  private async del(path: string): Promise<void> {
    await this.request(path, { method: 'DELETE' });
  }

  private async sendJsonForJson<T>(path: string, method: string, body: unknown): Promise<T> {
    const res = await this.sendJson(path, method, body);
    return (await res.json()) as T;
  }

  // ---- auth --------------------------------------------------------------

  /** The signed-in user, or null without a valid session. */
  async me(): Promise<User | null> {
    try {
      return await this.getJson<User>('/api/auth/me');
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return null;
      throw err;
    }
  }

  // ---- build info ------------------------------------------------------------

  /** GET /api/version. Public, so the login page footer can show it too. */
  getVersion(): Promise<VersionInfo> {
    return this.getJson('/api/version');
  }

  /** GET /api/instance. Public, so the login page can show the name too. */
  getInstance(): Promise<InstanceInfo> {
    return this.getJson('/api/instance');
  }

  // ---- users (administrators only) ----------------------------------------

  listUsers(): Promise<User[]> {
    return this.getJson('/api/users');
  }

  updateUser(id: number, input: UpdateUserInput): Promise<User> {
    return this.sendJsonForJson(`/api/users/${id}`, 'PUT', input);
  }

  /** Creates the service account of a third-party system that may only
   * receive notifications; 409 if a service account has the name already. */
  createNotificationReceiver(name: string): Promise<User> {
    return this.sendJsonForJson('/api/notification-receivers', 'POST', { name });
  }

  deleteUser(id: number): Promise<void> {
    return this.del(`/api/users/${id}`);
  }

  /** The owner's unexpired API tokens. */
  async listTokens(owner: TokenOwner): Promise<ApiToken[]> {
    const { tokens } = await this.getJson<{ tokens: ApiToken[] }>(tokensPath(owner));
    return tokens;
  }

  /** Issues an API token to the owner; its secret is only returned here. */
  createToken(owner: TokenOwner, input: CreateTokenInput): Promise<CreatedApiToken> {
    return this.sendJsonForJson(tokensPath(owner), 'POST', input);
  }

  revokeToken(owner: TokenOwner, id: string): Promise<void> {
    return this.del(`${tokensPath(owner)}/${encodeURIComponent(id)}`);
  }

  /** The public keys that act as the user, newest first. */
  listUserApiKeys(id: number): Promise<ApiKey[]> {
    return this.getJson(`/api/users/${id}/api-keys`);
  }

  createUserApiKey(id: number, input: CreateApiKeyInput): Promise<ApiKey> {
    return this.sendJsonForJson(`/api/users/${id}/api-keys`, 'POST', input);
  }

  deleteUserApiKey(id: number, keyId: string): Promise<void> {
    return this.del(`/api/users/${id}/api-keys/${keyId}`);
  }

  // ---- groups (administrators only) ---------------------------------------

  listGroups(): Promise<Group[]> {
    return this.getJson('/api/groups');
  }

  // ---- audit log (administrators only) -------------------------------------

  /** Audit log entries, newest first. */
  listAuditLog(query: AuditLogQuery = {}): Promise<AuditLogEntry[]> {
    const params = new URLSearchParams();
    if (query.action) params.set('action', query.action);
    if (query.before) params.set('before', String(query.before));
    if (query.limit) params.set('limit', String(query.limit));
    const qs = params.size > 0 ? `?${params}` : '';
    return this.getJson(`/api/audit-log${qs}`);
  }

  // ---- settings (changed by administrators only) ---------------------------

  getSettings(): Promise<Settings> {
    return this.getJson('/api/settings');
  }

  updateSettings(settings: Settings): Promise<Settings> {
    return this.sendJsonForJson('/api/settings', 'PUT', settings);
  }

  // ---- sync (administrators only) ------------------------------------------

  /** This instance's server UUID and public key, for other instances to register. */
  getSyncIdentity(): Promise<SyncIdentity> {
    return this.getJson('/api/sync/identity');
  }

  listSyncRemotes(): Promise<SyncRemote[]> {
    return this.getJson('/api/sync/remotes');
  }

  createSyncRemote(input: SyncRemoteInput): Promise<SyncRemote> {
    return this.sendJsonForJson('/api/sync/remotes', 'POST', input);
  }

  updateSyncRemote(id: string, input: SyncRemoteInput): Promise<SyncRemote> {
    return this.sendJsonForJson(`/api/sync/remotes/${id}`, 'PUT', input);
  }

  deleteSyncRemote(id: string): Promise<void> {
    return this.del(`/api/sync/remotes/${id}`);
  }

  /** Starts a full sync now; rejects with 409 if the remote is disabled. */
  async triggerSyncRemote(id: string): Promise<void> {
    await this.sendJson(`/api/sync/remotes/${id}/trigger`, 'POST');
  }

  /** The remote's recent sync activity, oldest first; kept in memory only. */
  listSyncRemoteLogs(id: string): Promise<SyncLogEntry[]> {
    return this.getJson(`/api/sync/remotes/${id}/logs`);
  }

  // ---- units ---------------------------------------------------------------

  listUnits(): Promise<Unit[]> {
    return this.getJson('/api/units');
  }

  createUnit(input: UnitInput): Promise<Unit> {
    return this.sendJsonForJson('/api/units', 'POST', input);
  }

  updateUnit(id: string, input: UnitInput): Promise<Unit> {
    return this.sendJsonForJson(`/api/units/${id}`, 'PUT', input);
  }

  /** Sets the unit's current position and records it in its history. */
  setUnitPosition(id: string, position: PositionInput): Promise<Unit> {
    return this.sendJsonForJson(`/api/units/${id}/position`, 'PUT', position);
  }

  /** Clears the unit's current position; its history is kept. */
  clearUnitPosition(id: string): Promise<Unit> {
    return this.sendJsonForJson(`/api/units/${id}/position`, 'DELETE', undefined);
  }

  /** Sets the unit's FMS status (0 to 9), reported now. */
  setUnitStatus(id: string, code: number): Promise<Unit> {
    return this.sendJsonForJson(`/api/units/${id}/status`, 'PUT', { code });
  }

  /** Acknowledges the unit's pending request of code 0, 5 or 9. */
  acknowledgeUnitStatusRequest(id: string, code: number): Promise<Unit> {
    return this.sendJsonForJson(
      `/api/units/${id}/status-requests/${code}/acknowledge`,
      'POST',
      undefined,
    );
  }

  /** Clears the unit's FMS status. */
  clearUnitStatus(id: string): Promise<Unit> {
    return this.sendJsonForJson(`/api/units/${id}/status`, 'DELETE', undefined);
  }

  /** The unit's position history, newest measurement first; `since` and `to`
   * (RFC 3339) limit it to positions measured in that timeframe. */
  listUnitPositions(
    id: string,
    range: { since?: string; to?: string } = {},
  ): Promise<PositionHistoryEntry[]> {
    const params = new URLSearchParams();
    if (range.since) params.set('since', range.since);
    if (range.to) params.set('to', range.to);
    const query = params.size > 0 ? `?${params}` : '';
    return this.getJson(`/api/units/${id}/positions${query}`);
  }

  /** The unit's notifications, newest first (GET /api/units/{id}/notifications). */
  listUnitNotifications(id: string): Promise<UnitNotification[]> {
    return this.getJson(`/api/units/${id}/notifications`);
  }

  /** The keys tracking apps report the unit's position with
   * (GET /api/units/{id}/tracking-keys). */
  listTrackingKeys(id: string): Promise<TrackingKey[]> {
    return this.getJson(`/api/units/${id}/tracking-keys`);
  }

  /** A new key for a tracking app; the response is the only time it is shown. */
  createTrackingKey(id: string, label: string): Promise<CreatedTrackingKey> {
    return this.sendJsonForJson(`/api/units/${id}/tracking-keys`, 'POST', { label });
  }

  deleteTrackingKey(id: string, keyId: string): Promise<void> {
    return this.del(`/api/units/${id}/tracking-keys/${keyId}`);
  }

  /** The local units as CSV (GET /api/units/csv); the groups column is only
   * included for administrators. */
  async exportUnitsCsv(): Promise<Blob> {
    const res = await this.request('/api/units/csv');
    return res.blob();
  }

  /** Creates and updates units from a CSV file: all rows or, on any error,
   * none. Rows match units by id, then by name. */
  async importUnitsCsv(file: Blob): Promise<UnitImportResult> {
    const res = await this.request('/api/units/csv', {
      method: 'POST',
      headers: { 'Content-Type': 'text/csv' },
      body: file,
    });
    return (await res.json()) as UnitImportResult;
  }

  deleteUnit(id: string): Promise<void> {
    return this.del(`/api/units/${id}`);
  }

  /** Opens the WebSocket that pushes every unit change (UnitEvent JSON
   * messages). Browsers can't set headers on a WebSocket, so the token goes
   * in the subprotocols "bearer, <token>" instead; a client certificate needs
   * none. */
  openUnitEvents(): WebSocket {
    const url = new URL('/api/units/events', window.location.href);
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
    const token = this.options.getToken();
    return new WebSocket(url, token ? ['bearer', token] : undefined);
  }
}
