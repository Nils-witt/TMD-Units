# Upgrading

The sections below go from the newest change to the oldest. The first tags are v1.0.0, the last GORM release, and
v2.0.0, the first release after the TMD unification: every section below ships in v2.0.0.

## Checklist

Upgrading from v1.0.0 (or an older build), the last release whose schema GORM built, to v2.0.0 changes all of the
following at once. Do them in one maintenance window:

1. **Start v1.0.0, the last GORM release, once** against the database, if it hasn't run there
   ([goose migrations](#to-the-goose-migrations-release)).
2. **Rename the variables**: `ADDR` → `HTTP_ADDR`, the `OIDC_*` names and `ADMIN_GROUP`; remove `JWT_SECRET`,
   `ADMIN_USERNAME`, `ADMIN_PASSWORD`, `SESSION_TTL` and `COOKIE_SECURE`; set `DATABASE_URL`
   ([OIDC-only](#the-provider-is-required), [runtime interface](#to-the-runtime-interface-release),
   [configuration](#configuration)).
3. **Make the provider's client public** and register `/callback`, `/login` and the back-channel logout URI
   ([OIDC-only](#the-provider-is-required)).
4. **Move probes from `/api/health` to `/health` and `/ready`** ([health checks](#health-checks)).
5. **Update the reverse proxy**: its rate limits and probes ([rate limiting](#rate-limiting),
   [Reverse proxy](../external/reverse-proxy.md)).
6. **Issue new API tokens** to users, scripts and service accounts, and to the TMD API if it holds one in
   `UNITS_TOKEN` by hand ([tmd-kit tokens](#to-the-tmd-kit-tokens-release)).
7. **Register the new server UUID on every sync remote**, if `server.uuid` was a random UUID
   ([server UUID](#the-server-uuid-is-replaced)).

## To the stricter tokens release

- **Access tokens must carry `scope` and `azp`** (or `client_id`), which tells them apart from ID tokens. **With Authentik this needs 2025.10 or later: older versions send no `scope`, and nobody could sign in.** Update Authentik first. The log names the reason once: "a token the OpenID provider signed is refused".
- Access tokens without `iat`, or valid for longer than `OIDC_MAX_TOKEN_LIFETIME` (24 hours), are refused too. Shorten the provider's access tokens rather than raising it.
- `OIDC_LOGOUT_RETENTION` is 48 hours instead of 24, and the server does not start unless it is at least 5 minutes longer than `OIDC_MAX_TOKEN_LIFETIME`. Remove a `24h` you set. Keep it longer than the API's `OFFLINE_PASS_TTL` too.
- Issuing API tokens needs a sign-in at the provider within the last 15 minutes (`TOKEN_LOGIN_MAX_AGE`); otherwise the answer is 403 (`urn:universam:problem:login-required`). Scripts that issue tokens with a renewed access token stop working. If the provider sends no `auth_time`, set it to `0`.
- New tokens are valid for a year at most (`TOKEN_MAX_LIFETIME`), also without an `expires_at`. Tokens issued before keep their expiry, also if they have none: revoke those you don't need.
- An address whose requests carry more than 60 different rejected credentials in a minute gets 429 (`RATE_LIMIT_AUTH_FAILURES_PER_MINUTE`).

## To the client certificates release

The server accepts the client certificates an mTLS proxy verified, and the web UI signs in with them
([Client certificates](../external/reverse-proxy.md#client-certificates-mtls)). They are off until `PROXY_AUTH_HEADER`
is set.

- **Before setting `PROXY_AUTH_HEADER`, make every proxy in `TRUSTED_PROXIES` clear or overwrite that header** on this
  server's host too, not only on the hosts of the other TMD services: otherwise anyone can sign in as anyone. The TMD
  `compose.yaml` passes the services' shared `PROXY_AUTH_HEADER` on to this server as well.
- Migration `00007` adds `users.email` and `users.disabled_at`; it runs on start. With `PROXY_AUTH_MATCH=email`, an
  account is found after its next sign-in with the provider.
- Read-only caches exchange data only at the same migration: update them together with the cloud.

## To the notifications release

Units get mission updates and aborts as well as alarms ([Notifications](../user/notifications.md)):

- Migration `00006` renames the table `unit_alarms` to `unit_notifications` and the column `users.alarms_only` to
  `users.notifications_only`; it runs on start. Stored alarms are kept. Change queries of your own that read either.
- Read-only caches exchange data only at the same migration: update them together with the cloud.
- The unit event stream (`/api/units/events`) sends alarms as `{type: "notification", notification: {kind: "alarm", …}}`
  instead of `{type: "alarm", alarm}`. The web UI, the TMD API and syncing instances need no change.
- `/api/alarms/events` is now `/api/notifications/events` and `/api/alarm-receivers` is `/api/notification-receivers`,
  without an alias: only builds between v2.1.0 and this release had them. Accounts and tokens created there keep
  working. Change the reverse proxy's WebSocket path ([Reverse proxy](../external/reverse-proxy.md)).
- `/api/units/{id}/alarms` still works, but is deprecated: use `/api/units/{id}/notifications`.
- Rolling the migration back deletes the mission updates and aborts, which the older release doesn't know.

## To the alarm receivers release

Third-party systems can receive alarms over a WebSocket, with a service account that may do nothing else
([Notifications](../user/notifications.md#receiving-notifications-in-other-systems)):

- A new migration adds the column `users.alarms_only`; it runs on start. Read-only caches exchange data only at the
  same schema, so update the cloud first, then the caches.
- Let the reverse proxy pass WebSocket upgrades on `/api/alarms/events`, with the long idle timeout of
  `/api/units/events` ([Reverse proxy](../external/reverse-proxy.md)).

## To the tracking apps release

Units can report their own position from tracking apps (OsmAnd protocol, [Tracking apps](../user/tracking-apps.md)):

- A new migration adds the table `tracking_keys`; it runs on start.
- A new public route, `GET` and `POST /api/osmand`, needs no bearer token: the tracking key in its query string
  authenticates it. Let the reverse proxy pass it, keep its query string out of the access log, and don't give it the
  strict limit of the unauthenticated routes: the server limits it itself
  ([Reverse proxy](../external/reverse-proxy.md#tracking-apps)).
- The audit log has two new actions, `tracking_key.create` and `tracking_key.delete`.

## To the English UI release

The web UI is in English only: the German translation and the language switcher are gone. Dates still follow the
browser's locale. Nothing changes for the server or its configuration.

## To the runtime interface release

The units server now shares the TMD services' runtime interface:

- `ADDR` is now `HTTP_ADDR` (still `:8080` by default). The server logs a warning while `ADDR` is set, and ignores it:
  rename it if it isn't `:8080`.
- `GET /api/health` is gone (404). Use `GET /health` (liveness), `GET /ready` (readiness) and `GET /api/status`
  (build and instance), as the image's `HEALTHCHECK` already does.

## To the tmd-kit tokens release

API tokens are now tmd-kit's (`tmd_units_api_…`, stored hashed), the same as in the other TMD services. The migration
`00003_kit_tokens` drops the table `sessions`: **every API token issued before stops working**, and none are carried
over. `JWT_SECRET` is no longer read (the server logs a warning while it is set); remove it.

- Users issue themselves new tokens under **API tokens** in the account menu (`/api/tokens`). Administrators no longer
  issue tokens to other users: the routes `/api/users/{id}/tokens` are gone.
- Programs get a service account: a member of `ADMIN_GROUP` issues its tokens on the **Users** page (**New service
  account**) or at `/api/service-accounts/{name}/tokens`. `ADMIN_GROUP` must reach the server in the access token's
  groups claim (`OIDC_GROUPS_CLAIM`), since these routes read the groups from the token, not from the account.
- The TMD API's `UNITS_TOKEN`, where it is set by hand, must be replaced with a new token (for instance a service
  account `api`'s). With service discovery, the API gets a new token by itself on its next 401.
- With `AMQP_URL` set, the server now also listens on the fanout exchange `tmd.users` (queue `tmd.users.units`) and
  revokes the tokens of users the identity provider's sync reports disabled or deleted.

Rolling back restores the table `sessions` empty; tokens issued in the meantime are lost with the tmd-kit tables.

## To the OIDC-only release

Everyone signs in at the OpenID Connect provider now, and the web UI does so itself (oidc-client-ts, authorization
code flow with PKCE) instead of the server running the flow. Local accounts with passwords, the login form and the
sign-in sessions are gone. Check each item below before starting the new image.

### The provider is required

The server refuses to start without `OIDC_ISSUER` and `OIDC_CLIENT_ID`, and discovers the provider at startup.

| Before | Now |
| --- | --- |
| `OIDC_ISSUER_URL` | `OIDC_ISSUER` |
| `OIDC_CLIENT_ID` (confidential client) | `OIDC_CLIENT_ID`, a **public** client (no secret) |
| `OIDC_CLIENT_SECRET`, `OIDC_REDIRECT_URL`, `OIDC_DISPLAY_NAME` | gone |
| `OIDC_EXTRA_SCOPES` | `OIDC_SCOPES`, the full list (default `openid profile email offline_access`) |
| `OIDC_ADMIN_GROUP` | `ADMIN_GROUP` |
| `OIDC_ACCESS_TOKEN_AUDIENCE` | `OIDC_AUDIENCE` (default: the client ID) |
| `OIDC_ACCESS_TOKEN_ISSUERS` | `OIDC_TRUSTED_ISSUERS`, or `OIDC_READONLY_ISSUERS` for read-only access |
| `ADMIN_USERNAME`, `ADMIN_PASSWORD`, `SESSION_TTL`, `COOKIE_SECURE` | gone |

The server logs a warning for each old variable still set. At the provider, make the client public, register the
redirect URI `https://<host>/callback` and the post-logout redirect URI `https://<host>/login` (the old
`/api/auth/oidc/callback` is gone), and the back-channel logout URI `https://<host>/api/auth/backchannel-logout` if
the provider supports it. Its access tokens must be JWTs carrying `OIDC_AUDIENCE`.

### Accounts

The migration `00002_oidc_only` drops the users' password hashes and ends every sign-in session; API tokens stay.
Accounts already linked to the provider keep working on their next sign-in. Accounts that only had a password can't
sign in any more: delete them, or keep them for their API tokens. Set `ADMIN_GROUP`, or make sure an administrator's
account is linked to the provider before upgrading: there is no local administrator to fall back on.

`JWT_SECRET` now only signs API tokens; keep it, or the issued API tokens stop working (until the tmd-kit tokens
release above, which retires it).

### Back-channel logout

With `AMQP_URL` set, back-channel logouts are shared with the other TMD services on the fanout exchange `oidc.logout`
(`AMQP_LOGOUT_EXCHANGE`), through the queue `oidc.logout.units` (`AMQP_LOGOUT_QUEUE`).

### Rate limiting

The server no longer throttles failed password sign-ins. Move the proxy's strict limit from the old sign-in routes to
`/ui-config` and `/api/auth/backchannel-logout`; see [Reverse proxy](../external/reverse-proxy.md#rate-limiting).

## To the goose migrations release

The server now migrates its database with versioned [goose](https://github.com/pressly/goose) migrations instead of
GORM's AutoMigrate. On start it applies the missing ones, recorded in the table `goose_db_version`; instances
starting together wait for the one migrating.

The first migration is a baseline of the schema the last GORM release left: it adopts such a database without
changing it, and creates the schema in an empty one. It no longer runs the one-time conversions the GORM releases
ran on every start (the first entry of each unit's position history, and moving the statuses 0, 5 and 9 into
status requests). A database that hasn't been started with the last GORM release since those conversions arrived
must first be: start v1.0.0 (`ghcr.io/nils-witt/tmd-units:1.0.0`), the last GORM build, once against it, then this
one.

Rolling back to a GORM build works: the schema is the same, and GORM ignores `goose_db_version`.

## To the tmd-kit release

The units server now uses the packages the TMD services share (tmd-kit) for its identity, logs, health checks and
OIDC access tokens. Check each item below before starting the new image.

### The server UUID is replaced

An instance whose `KEYS_DIR/server.uuid` holds an older random UUID (version 4) gets a new UUIDv7 on first start;
the key pair stays. The server logs a warning naming the old and the new UUID. Every remote this instance syncs from
still knows it by the old UUID and refuses its requests until, on each remote, an administrator registers the same
public key as an API key under the new UUID (and deletes the old one). The new UUID is on the **Sync** page.

Instances that sync from no remote need nothing. Instances created since then already have a UUIDv7.

### Logs are JSON

Logs are written as JSON by default. Set `LOG_FORMAT=text` for the previous format, and `LOG_LEVEL` (`debug`,
`info`, `warn`, `error`) for the minimum level.

### One access token audience

`OIDC_ACCESS_TOKEN_AUDIENCE` takes a single audience. A comma-separated list stops the server at start; keep the one
the access tokens carry.

### Health checks

`GET /health` (liveness) and `GET /ready` (readiness: the database answers; 503 while stopping) replace
`GET /api/health`, which still answers but will be removed. `GET /api/status` reports the build and the instance.
The image's `HEALTHCHECK` (`units healthcheck`) probes `/health`. Point external health checks and the reverse proxy
at `/health`.

### Configuration

The variables keep their names. Three things are stricter:

- `DATABASE_URL` is required: it no longer falls back to `postgres://app:app@localhost:5432/app?sslmode=disable`.
  Set it, as the TMD deployment's `compose.yaml` does.
- `ADDR` must be `host:port` (such as `:8080`), and `SESSION_TTL` must be positive. Both used to fail later or not
  at all.
- A `.env` file in the working directory is read on start, for local development; variables set in the environment
  win. The image has none.
