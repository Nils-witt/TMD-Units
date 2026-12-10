# Units, sync, alarms and the audit log

What the units server does beyond storing units, and its routes. The variables are in the [README's Configuration](../README.md#configuration).

## Syncing units between instances

An instance can mirror the units of other instances ("sync remotes"), the same way [TMD-Tiles](https://github.com/Nils-witt/TMD-Tiles) mirrors maps. Mirrored units keep their IDs, show which instance they come from, and can only be changed there: editing, moving or deleting one locally is refused with `409 Conflict`. Their position history is recorded locally as positions arrive. Their status requests (FMS 0, 5 and 9, which wait to be acknowledged instead of changing the status) are mirrored with them; acknowledging one on the mirror acknowledges it on the instance it comes from, as the user the mirror syncs as, and the change comes back through sync.

Each instance has a persistent identity in `KEYS_DIR` (default `./data/keys`), created on first start: a server UUID (`server.uuid`, a UUIDv7; an older random UUID is replaced on start, see [Upgrading](UPGRADING.md)) and a 4096-bit RSA key pair (`server.key`, `server.pub`). Keep this directory on persistent storage (in Docker, mount a volume and set `KEYS_DIR`, e.g. `/data/keys`): a new identity has to be registered again on every remote.

To let instance B sync from instance A:

1. On B, open **Sync** and copy the server UUID and public key.
2. On A, open **Users**, pick (or create) a user allowed to read units, and add them under **API keys**: the key ID is B's server UUID, the public key B's.
3. On B, under **Sync**, add A with its URL (e.g. `https://units-a.example.com`).

B then lists A's units right away and every poll interval ("full sync"), and follows A's unit event stream in between, so changes arrive within about a second. Every request is signed with a fresh RS256 JWT (valid 5 minutes, `kid` = B's server UUID) that A checks against the registered public key; A accepts such tokens for up to an hour of lifetime. Units A lists that B has itself (e.g. when both sync from each other) are left alone. A unit that disappears from A is deleted on B; deleting the remote on B keeps its units as ordinary local units. The **Sync** page shows each remote's last full sync and a log of recent activity (kept in memory only).

## Alarms

Other systems, such as a dispatch system, alarm a unit with `POST /api/units/{id}/alarms`, authenticated like any API client (an API token, for instance a service account's, or an OIDC access token). An alarm needs coordinates (`lat`, `lon`) and a `title`; an `address`, free-text `details` (line breaks allowed), a `referenceId` (the sender's own ID, e.g. the incident number) and the `timestamp` it was raised (default: now) are optional. Alarms are kept as a history per unit and need no acknowledgement. The `referenceId` is unique per unit: sending an alarm with it again updates that alarm instead of adding another, so senders can resend and correct alarms safely.

Each alarm is pushed on the unit event stream as `{type: "alarm", id: <unit id>, alarm}`; the UI then shows it in a notification, under **Alarms** on the Units page, and as an orange pin while the unit's track is shown on the map. Alarms are deleted with their unit, and are not synced: an alarm sent to a mirrored unit stays on the instance that received it. Receiving and updating alarms is recorded in the audit log (`unit.alarm_create`, `unit.alarm_update`), without the coordinates.

## Audit log

Administrators can see who created, changed or deleted which users, API tokens, API keys, sync remotes and units, on the Audit log page or at `GET /api/audit-log`. A unit's position is never recorded, including removing it, since the position history already covers it; an update that changes only the position leaves no entry. Entries are kept forever unless `AUDIT_LOG_RETENTION` is set to a duration (e.g. `2160h` for 90 days); older entries are then deleted hourly.

## Routes

The full API is described in [`api/openapi.yaml`](../api/openapi.yaml) (OpenAPI 3.1).

| Method | Path               | Description                          |
|--------|--------------------|--------------------------------------|
| GET    | `/ui-config`       | `{oidc: {issuer, clientId, scope}}`: what the web UI signs in with (public) |
| POST   | `/api/auth/backchannel-logout` | The provider's back-channel logout (`logout_token` form field; public) |
| GET    | `/api/auth/me`     | Current user (401 if signed out)     |
| GET    | `/api/users`       | List users (admin)                   |
| PUT    | `/api/users/{id}`  | `{isAdmin}` (admin)                  |
| DELETE | `/api/users/{id}`  | Delete user (admin)                  |
| GET    | `/api/users/{id}/api-keys` | List the user's API keys (admin) |
| POST   | `/api/users/{id}/api-keys` | `{id, name, publicKeyPem}`: register a public key (admin) |
| DELETE | `/api/users/{id}/api-keys/{keyId}` | Delete an API key (admin) |
| GET    | `/api/tokens` | `{tokens}`: your API tokens (signed in at the provider) |
| POST   | `/api/tokens` | `{name, expires_at}`: issue yourself an API token |
| DELETE | `/api/tokens/{id}` | Revoke one of your API tokens |
| GET    | `/api/service-accounts/{name}/tokens` | A service account's API tokens (`ADMIN_GROUP`) |
| POST   | `/api/service-accounts/{name}/tokens` | `{name, expires_at}`: issue a service account a token (`ADMIN_GROUP`) |
| DELETE | `/api/service-accounts/{name}/tokens/{id}` | Revoke a service account's token (`ADMIN_GROUP`) |
| GET    | `/api/groups`      | List groups with members (admin)     |
| GET    | `/api/settings`    | `{mapStyleUrl}`: instance-wide settings |
| PUT    | `/api/settings`    | `{mapStyleUrl}`; empty restores the default (admin) |
| GET    | `/api/sync/identity` | `{serverUuid, publicKeyPem}`: this instance's sync identity (admin) |
| GET    | `/api/sync/remotes` | List sync remotes with their last sync status (admin) |
| POST   | `/api/sync/remotes` | `{name, baseUrl, pollIntervalSec, enabled}` (admin) |
| GET    | `/api/sync/remotes/{id}` | Get a sync remote (admin) |
| PUT    | `/api/sync/remotes/{id}` | Same body as POST (admin) |
| DELETE | `/api/sync/remotes/{id}` | Delete a sync remote; its units stay as local ones (admin) |
| POST   | `/api/sync/remotes/{id}/trigger` | Start a full sync now (admin) |
| GET    | `/api/sync/remotes/{id}/logs` | Recent sync activity, oldest first (admin) |
| GET    | `/api/audit-log?limit=&before=&action=&actor=&targetType=&targetId=&since=&to=` | Audit log, newest first (admin) |
| GET    | `/api/units`       | List units                           |
| POST   | `/api/units`       | `{name, position?: {lat, lon, height?, accuracy?, speed?, course?, timestamp?}, symbol?, tacticalName?}` |
| GET    | `/api/units/events` | WebSocket pushing `{type, id, unit?}` on every unit create/update/delete |
| GET    | `/api/units/csv`   | Export the local units as CSV        |
| POST   | `/api/units/csv`   | Import units from CSV (up to 4 MiB)  |
| GET    | `/api/units/{id}`  | Get unit by UUID                     |
| PUT    | `/api/units/{id}/position` | Sets the unit's position |
| DELETE | `/api/units/{id}/position` | Clears the unit's position |
| PUT    | `/api/units/{id}/status` | `{code: 0-9, timestamp?}`: sets the FMS status; the same status again changes nothing. 0, 5 and 9 are requests: the status stays, and the unit's request of that code is replaced, pending |
| POST   | `/api/units/{id}/status-requests/{code}/acknowledge` | Acknowledges the unit's request of code 0, 5 or 9; a synced unit's at its remote |
| DELETE | `/api/units/{id}/status` | Clears the FMS status |
| GET    | `/api/units/{id}/positions?limit=&since=&to=` | Position history, newest first; `since` and `to` (RFC 3339) limit it to measurements in that timeframe |
| GET    | `/api/units/{id}/alarms?limit=&since=&to=` | The unit's alarms, newest first; same parameters as the position history |
| POST   | `/api/units/{id}/alarms` | `{lat, lon, title, address?, details?, referenceId?, timestamp?}`: alarms the unit (201); the `referenceId` of one of its alarms updates that one (200) |
| PUT    | `/api/units/{id}`  | Same body as POST; a missing position clears it |
| PATCH  | `/api/units/{id}`  | Changes only the fields sent; null clears. A PUT or PATCH that changes nothing leaves `updatedAt` alone and sends no event |
| DELETE | `/api/units/{id}`  | Delete unit                          |
| GET    | `/api/version`     | Build info (tmd-kit buildinfo: `version`, `commit`, `commit_time`, `build_time`, `modified`, `go_version`) |
| GET    | `/api/instance`    | `{name?}`: instance name             |
| GET    | `/api/status`      | Build info and the instance (tmd-kit): `instance` is the server UUID, `instance_name` the `INSTANCE_NAME` |
| GET    | `/health`          | Liveness: the process serves HTTP (no dependency checked) |
| GET    | `/ready`           | Readiness: the database answers; `503` while shutting down |
