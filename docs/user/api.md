# API and routes

Requests carry a bearer token ([Sign-in and tokens](../configuration/authentication.md)), or come through an mTLS proxy with a client certificate ([Client certificates](../external/reverse-proxy.md#client-certificates-mtls)).

The full API is described in [`api/openapi.yaml`](https://github.com/Nils-witt/TMD-Units/blob/main/api/openapi.yaml) (OpenAPI 3.1).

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
| POST   | `/api/notification-receivers` | `{name}`: create a service account that may only receive notifications (admin; 409 if the name is taken) |
| GET    | `/api/tokens` | `{tokens, max_lifetime_seconds, login_required}`: your API tokens (signed in at the provider) |
| POST   | `/api/tokens` | `{name, expires_at}`: issue yourself an API token ([limits](#limits-of-api-tokens)) |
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
| GET    | `/api/units/events` | WebSocket pushing `{type, id, unit?, notification?}` on every unit create/update/delete and every notification |
| GET    | `/api/notifications/events?since=&kinds=` | WebSocket pushing `{type, unit, notification}` for every notification, after those since `since` ([Notifications](notifications.md#receiving-notifications-in-other-systems)) |
| GET    | `/api/units/csv`   | Export the local units as CSV        |
| GET    | `/api/units/positions?at=` | Where every unit was at `at` (RFC 3339): its newest position measured at or before it, `[{unitId, lat, lon, height, accuracy, speed, course, timestamp, recordedAt}]`; units without one are left out |
| POST   | `/api/units/csv`   | Import units from CSV (up to 4 MiB)  |
| GET    | `/api/units/{id}`  | Get unit by UUID                     |
| PUT    | `/api/units/{id}/position` | Sets the unit's position |
| DELETE | `/api/units/{id}/position` | Clears the unit's position |
| PUT    | `/api/units/{id}/status` | `{code: 0-9, timestamp?}`: sets the FMS status; the same status again changes nothing. 0, 5 and 9 are requests: the status stays, and the unit's request of that code is replaced, pending |
| POST   | `/api/units/{id}/status-requests/{code}/acknowledge` | Acknowledges the unit's request of code 0, 5 or 9; a synced unit's at its remote |
| DELETE | `/api/units/{id}/status` | Clears the FMS status |
| GET    | `/api/units/{id}/positions?limit=&since=&to=` | Position history, newest first; `since` and `to` (RFC 3339) limit it to measurements in that timeframe |
| GET    | `/api/units/{id}/notifications?kind=&limit=&since=&to=` | The unit's notifications, newest first; same parameters as the position history |
| POST   | `/api/units/{id}/notifications` | `{kind, lat?, lon?, title?, address?, details?, referenceId?, changed?, timestamp?}`: notifies the unit (201), or updates the notification it repeats (200) ([Notifications](notifications.md)) |
| GET    | `/api/units/{id}/alarms?limit=&since=&to=` | Deprecated: the unit's alarms only |
| POST   | `/api/units/{id}/alarms` | Deprecated: `{lat, lon, title, address?, details?, referenceId?, timestamp?}`, a notification of the kind `alarm` |
| GET    | `/api/units/{id}/tracking-keys` | The unit's tracking app keys, without the keys ([Tracking apps](tracking-apps.md)) |
| POST   | `/api/units/{id}/tracking-keys` | `{label?}`: a new key (201); `key` is in this response only. Not for mirrored units (409) |
| DELETE | `/api/units/{id}/tracking-keys/{keyId}` | Deletes a key; its app can no longer report |
| GET, POST | `/api/osmand?id=<key>&lat=&lon=&…` | A tracking app's report (OsmAnd protocol), authenticated by the key, no token ([Tracking apps](tracking-apps.md)) |
| PUT    | `/api/units/{id}`  | Same body as POST; a missing position clears it |
| PATCH  | `/api/units/{id}`  | Changes only the fields sent; null clears. A PUT or PATCH that changes nothing leaves `updatedAt` alone and sends no event |
| DELETE | `/api/units/{id}`  | Delete unit                          |
| GET    | `/api/version`     | Build info (tmd-kit buildinfo: `version`, `commit`, `commit_time`, `build_time`, `modified`, `go_version`) |
| GET    | `/api/instance`    | `{name?}`: instance name             |
| GET    | `/api/replica/…`   | The change log for [read-only caches](../operations/caches.md), with `INSTANCE_ROLE` only; signed by the instances |
| GET    | `/api/status`      | Build info and the instance (tmd-kit): `instance` is the server UUID, `instance_name` the `INSTANCE_NAME` |
| GET    | `/health`          | Liveness: the process serves HTTP (no dependency checked) |
| GET    | `/ready`           | Readiness: the database answers; `503` while shutting down |

## Limits of API tokens

Issuing one needs a sign-in at the provider within `TOKEN_LOGIN_MAX_AGE` (15 minutes), so a stolen access token is not enough: otherwise the answer is 403 with the type `urn:universam:problem:login-required`, and the client signs in again with `prompt=login`. A token is valid for `TOKEN_MAX_LIFETIME` (a year) at most, which is also what one without an `expires_at` gets; a later one is a 400. The lists say what applies in `max_lifetime_seconds` (null: no limit) and `login_required`.
