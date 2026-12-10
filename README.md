# TMD-Units (tmd-units)

The TMD units server (module `nilswitt.dev/tmd-units`, binary `units`): a Go web server (net/http + pgx + PostgreSQL, migrated with goose) where everyone signs in at an OpenID Connect provider: the web UI does so itself (oidc-client-ts) and sends the provider's access tokens as `Authorization: Bearer` tokens. The UI in `frontend/` (Vite + React, MUI, React Router, TanStack Query, i18next with English and German) follows the structure of [TMD-Tiles](https://github.com/Nils-witt/TMD-Tiles)'s frontend and is built and embedded into the Go binary.

In the TMD stack it is the units server of Universam: the [TMD-API](https://github.com/Nils-witt/TMD-API) follows its units' FMS statuses and positions, and dispatch systems alarm units through it. To run it behind a reverse proxy (TLS, forwarded headers, WebSockets, rate limiting), see [docs/REVERSE-PROXY.md](docs/REVERSE-PROXY.md).

## Features

- **Units** with a name, tactical name and symbol, live **positions** (with a position history) and an **FMS status** (0-9). FMS 0, 5 and 9 are **status requests** that wait to be acknowledged instead of changing the status.
- **Alarms** sent to a unit by other systems (e.g. a dispatch system), kept as a history and pushed live.
- **Live updates** of every unit change over a WebSocket (`/api/units/events`).
- **CSV import and export** of units.
- **Map** of the units (MapLibre; OpenStreetMap or any style an administrator sets).
- **Sync between instances**: mirror the units of other instances, signed with each instance's key pair.
- **Users** from an OpenID Connect provider, with group sync and an admin group; API tokens (for users and service accounts) and RS256 API keys for API clients, and the access tokens of other trusted applications.
- **Service discovery** over RabbitMQ: hands the TMD API its token automatically.
- **Audit log** of changes, with optional retention.
- **Web UI** embedded in the binary, in English and German.

## Dependencies

| Dependency | Required | Used for |
|---|---|---|
| PostgreSQL | yes | Units, positions, alarms, users, tokens, sync remotes, audit log |
| Disk (`KEYS_DIR`) | yes | The instance's sync identity (server UUID and RSA key pair) |
| OpenID Connect provider (Keycloak, Authentik, ...) | yes | Sign-in, group sync, back-channel logout |
| RabbitMQ | no | Service discovery for the TMD services, sharing back-channel logouts |
| Other TMD units server instances | no | Sync remotes |

Clients in the TMD stack: the [TMD-API](https://github.com/Nils-witt/TMD-API) reads the units with a service token, and other web apps (e.g. MapExplorer) can call the API from the browser.

## Quick start

```sh
cp .env.example .env                                # local settings; go run reads .env
docker compose up -d postgres                       # start Postgres (the DATABASE_URL in .env.example)
npm --prefix frontend ci && npm --prefix frontend run build   # build the UI that go:embed picks up
go run ./cmd/units                                  # run on :8080 (set OIDC_ISSUER and OIDC_CLIENT_ID in .env)
```

The server needs an OpenID Connect provider: it refuses to start without `OIDC_ISSUER` and `OIDC_CLIENT_ID`, and it reaches the provider at startup. Set `ADMIN_GROUP` to a group whose members become administrators with their next request; see [Users and sign-in](#users-and-sign-in).

On startup the server also migrates the database: the versioned migrations in `internal/infrastructure/postgres/migrations` run with [goose](https://github.com/pressly/goose), and instances starting together wait for the one migrating. A database the GORM releases created is adopted as it is, if the last GORM release has run on it; see [Upgrading](docs/UPGRADING.md).

## Users and sign-in

Everyone signs in at the OpenID Connect provider (Keycloak, Authentik, Entra ID, Dex, …); the server has no passwords of its own. The web UI signs in itself (authorization code flow with PKCE, [oidc-client-ts](https://github.com/authts/oidc-client-ts)), reading the provider and client from the public `GET /ui-config`, and sends the access token with every request. Register `OIDC_CLIENT_ID` at the provider as a **public** client (no secret) with:

- the redirect URI `https://<host>/callback` and the post-logout redirect URI `https://<host>/login`;
- the scopes in `OIDC_SCOPES` (default `openid profile email offline_access`); `offline_access` gets the refresh token the UI renews its tokens with;
- access tokens that are JWTs with the client ID in `aud` (or set `OIDC_AUDIENCE` to what they carry), ideally with the groups claim (`OIDC_GROUPS_CLAIM`);
- the back-channel logout URI `https://<host>/api/auth/backchannel-logout`, if the provider supports it.

The UI's Content-Security-Policy allows it to connect to the provider's origins (discovery, token and userinfo endpoints).

A token's subject (`sub`) resolves to an account, created on first use and named after the `preferred_username` claim (or the email, or the subject). Anyone who can sign in at the provider gets an account, so restrict access to the client at the provider if needed. Accounts of earlier versions with a password, but not linked to the provider, can no longer sign in; administrators can delete them.

Groups are synced from the provider: each access token that carries the `OIDC_GROUPS_CLAIM` claim (default `groups`) makes the user a member of exactly those groups, creating groups seen for the first time; a token without the claim leaves them alone. Groups are kept after their last member leaves. Administrators see them on the read-only **Groups** page and as chips on the **Users** page. Some providers only send groups when asked for them: add `groups` to `OIDC_SCOPES` (Dex), or a groups mapper to the client (Keycloak).

Set `ADMIN_GROUP` to a group name: its members get the administrator role, and everyone else signing in through the provider loses it. The Users page then locks the role of provider accounts. Without `ADMIN_GROUP` the server logs a warning, and only existing administrators can grant the role. Administrators manage accounts on the **Users** page: grant or revoke the administrator role (where `ADMIN_GROUP` doesn't decide it), manage service accounts' API tokens and delete accounts. They can't remove their own role or delete their own account.

### API tokens

Signed-in users issue themselves API tokens (`tmd_units_api_…`) under **API tokens** in the account menu, or at `/api/tokens`, for devices and scripts: a token acts as its user, with a name and an expiry of the user's choice (or none). Members of `ADMIN_GROUP` (from the access token's groups claim) issue tokens to service accounts on the **Users** page (**New service account**), or at `/api/service-accounts/{name}/tokens`: a service account `service:<name>` is another program, acting as an account without administrator rights that is created on the first use of one of its tokens. Tokens are managed only after a sign-in at the provider, never with a token. The server keeps only their hashes; a token is shown once, when it is created.

A user's tokens stop working when their account is deleted, or, with `AMQP_URL` set, when the identity provider's sync reports the user disabled or deleted (tmd-kit's userbus, fanout exchange `tmd.users`, queue `tmd.users.units`). The token routes and their storage come from tmd-kit's `tokens`, the same in every TMD service. Tokens issued by earlier versions (signed with `JWT_SECRET`) no longer work; see [docs/UPGRADING.md](docs/UPGRADING.md).

### Access tokens of other applications

Other applications' users can call the API with their own access tokens, as `Authorization: Bearer <access token>` (or as the WebSocket subprotocol token):

- `OIDC_TRUSTED_ISSUERS`: comma-separated issuers whose access tokens get full access, if they carry `OIDC_AUDIENCE` (by default the client ID).
- `OIDC_READONLY_ISSUERS`: comma-separated issuers whose access tokens, for any audience, may only make GET and HEAD requests, and never reach the administrator routes. In the TMD stack, Universam's (the SPA's) issuer.

Every issuer is discovered at startup (`/.well-known/openid-configuration`, within `OIDC_DISCOVERY_TIMEOUT`). A token must name one of them in `iss`, be signed with one of that issuer's published keys (its JWKS), and be unexpired; ID tokens are rejected, and so are opaque (non-JWT) access tokens.

Accounts are keyed by `sub` alone, not by issuer, so the same subject arriving from any of these issuers is one account. **Only trust issuers that share one subject namespace** (e.g. the same identity provider reachable under several issuer URLs): any trusted issuer can act as any account whose `sub` it can put into a token. If several accounts are already linked to the same subject, the oldest one is used. A verified token is reused for up to a minute before it is checked again.

### Back-channel logout

When a user's session at the provider ends, the provider can post a logout token to `POST /api/auth/backchannel-logout` (OpenID Connect Back-Channel Logout 1.0). The server then refuses that user's (or that provider session's) access tokens issued before it, remembers the logout for `OIDC_LOGOUT_RETENTION` (longer than the provider's access tokens live) and, with `AMQP_URL` set, shares it with the other TMD services over the fanout exchange `AMQP_LOGOUT_EXCHANGE` (default `oidc.logout`, tmd-kit `logoutbus`), and applies theirs. Open unit event streams are not closed; they end when they reconnect with the refused token.

## Syncing units between instances

An instance can mirror the units of other instances ("sync remotes"), the same way [TMD-Tiles](https://github.com/Nils-witt/TMD-Tiles) mirrors maps. Mirrored units keep their IDs, show which instance they come from, and can only be changed there: editing, moving or deleting one locally is refused with `409 Conflict`. Their position history is recorded locally as positions arrive. Their status requests (FMS 0, 5 and 9, which wait to be acknowledged instead of changing the status) are mirrored with them; acknowledging one on the mirror acknowledges it on the instance it comes from, as the user the mirror syncs as, and the change comes back through sync.

Each instance has a persistent identity in `KEYS_DIR` (default `./data/keys`), created on first start: a server UUID (`server.uuid`, a UUIDv7; an older random UUID is replaced on start, see [Upgrading](docs/UPGRADING.md)) and a 4096-bit RSA key pair (`server.key`, `server.pub`). Keep this directory on persistent storage (in Docker, mount a volume and set `KEYS_DIR`, e.g. `/data/keys`): a new identity has to be registered again on every remote.

To let instance B sync from instance A:

1. On B, open **Sync** and copy the server UUID and public key.
2. On A, open **Users**, pick (or create) a user allowed to read units, and add them under **API keys**: the key ID is B's server UUID, the public key B's.
3. On B, under **Sync**, add A with its URL (e.g. `https://units-a.example.com`).

B then lists A's units right away and every poll interval ("full sync"), and follows A's unit event stream in between, so changes arrive within about a second. Every request is signed with a fresh RS256 JWT (valid 5 minutes, `kid` = B's server UUID) that A checks against the registered public key; A accepts such tokens for up to an hour of lifetime. Units A lists that B has itself (e.g. when both sync from each other) are left alone. A unit that disappears from A is deleted on B; deleting the remote on B keeps its units as ordinary local units. The **Sync** page shows each remote's last full sync and a log of recent activity (kept in memory only).

## Development

Run the Go server (`go run ./cmd/units`) and, in another terminal, `npm --prefix frontend run dev`. Vite serves the UI with hot reload on http://localhost:5173 and proxies `/api` and `/ui-config` to `:8080`. To sign in there, also register `http://localhost:5173/callback` as a redirect URI and `http://localhost:5173/login` as a post-logout redirect URI of the client.

```sh
make help              # list the targets
make ui                # build the embedded UI into frontend/dist
make build             # bin/units, with whatever is in frontend/dist
make run               # go run ./cmd/units
make test              # tests with -race -shuffle=on (database tests need TEST_DATABASE_URL, skipped otherwise)
make cover             # coverage profile, report only
make lint              # golangci-lint v2 (.golangci.yaml, the shared TMD config) and oxlint for the UI
make fmt               # format Go and UI; make fmt-check fails on unformatted files
make vuln              # govulncheck
make check             # lint, vuln and test: what CI runs
make docker            # build the container image
make hooks             # enable the git pre-commit hook (once per clone)
```

`go build` embeds whatever is in `frontend/dist`, so run `make ui` before building the binary (the Dockerfile does this).

### Pre-commit hook

`make hooks` points git at the versioned hooks in [`.githooks/`](.githooks/pre-commit). On every commit the hook checks the staged files:

| Check | What it does |
|---|---|
| Hygiene | trailing whitespace and conflict markers, missing final newline, files over 1 MiB, YAML syntax (`tools/yamlcheck`) |
| Secrets | rejects `.env*` (except `.env.example`) and key files. Uses [gitleaks](https://github.com/gitleaks/gitleaks) if installed, otherwise built-in patterns |
| Go (only when Go files changed) | `go mod tidy -diff`, `golangci-lint fmt --diff`, `golangci-lint run`, `go test -short ./...` |
| UI (only when `frontend/` changed) | oxlint, and Prettier on the staged UI files |

Run the checks without committing via `./.githooks/pre-commit`, and skip them once with `git commit --no-verify`.

## CI

`.github/workflows/ci.yaml` runs on pushes to `main` and on pull requests: `go mod verify`, a `go mod tidy` check, the build, `go test -race -shuffle=on` with the database tests against a PostgreSQL service, golangci-lint, govulncheck, the UI's format check, lint and build, and a check that the shared section of `CLAUDE.md` matches the TMD root's copy (read with the Actions secret `TMD_ROOT_TOKEN`; Dependabot runs skip it). CodeQL scans the Go and TypeScript code. The Docker workflow builds the image on pull requests too and scans it with Trivy; fixable HIGH and CRITICAL findings fail it. Dependabot (`.github/dependabot.yaml`) opens daily updates for Go modules, npm packages, GitHub Actions and the Docker base images.

## Releasing

Releases are built with [GoReleaser](https://goreleaser.com) (`.goreleaser.yaml`). Pushing a `v*` tag runs `.github/workflows/release.yaml`, which builds the UI, cross-compiles the server for Linux, macOS and Windows (amd64 and arm64), and publishes the archives to a GitHub release. The Docker workflow pushes the scanned image to `ghcr.io/nils-witt/tmd-units` with the semver tags and `latest`; pushes to `main` publish the `main` tag. The version is stamped into the binary and logged at startup.

Try a local build without publishing with `goreleaser release --snapshot --clean` (output in `dist/`).

## Configuration

See `.env.example`.

Variables of earlier versions that are no longer read (`ADMIN_USERNAME`, `ADMIN_PASSWORD`, `SESSION_TTL`, `COOKIE_SECURE`, `JWT_SECRET`, `OIDC_ISSUER_URL`, `OIDC_CLIENT_SECRET`, `OIDC_REDIRECT_URL`, `OIDC_DISPLAY_NAME`, `OIDC_ADMIN_GROUP`, `OIDC_EXTRA_SCOPES`, `OIDC_ACCESS_TOKEN_AUDIENCE`, `OIDC_ACCESS_TOKEN_ISSUERS`) are logged as a warning at startup, with what replaced them.

Set `INSTANCE_NAME` to label the deployment (e.g. `Kreis Nord`); it replaces the product name in the page title and header.

The map shows OpenStreetMap by default. Administrators can switch it to any MapLibre style on the Settings page (e.g. basemap.de's `https://sgx.geodatenzentrum.de/gdz_basemapde_vektor/styles/bm_web_col.json`); it is stored in the database and applies to all users. The Content-Security-Policy then also allows the style URL's origin, so the style's tiles, sprites and fonts must come from that same origin. During `npm run dev`, `VITE_MAP_STYLE_URL` (e.g. in `frontend/.env.local`) overrides the setting.

To let other web apps (such as [MapExplorer](https://github.com/Nils-witt/MapExplorer)) use the API from the browser, set `CORS_ALLOWED_ORIGINS` to their origins, comma-separated (e.g. `https://maps.example.com,http://localhost:5173`). The API then answers CORS requests from them; everyone else stays same-origin only. (The unit event WebSocket doesn't check the origin at all.) Write each origin as the browser sends it: scheme and host, a port only if it's not the default. Wildcards are rejected. Those apps authenticate with bearer tokens only (credentialed requests aren't allowed), typically access tokens from their own sign-in: list their issuers in `OIDC_TRUSTED_ISSUERS` or `OIDC_READONLY_ISSUERS` to accept those tokens.

Behind a reverse proxy, set `TRUSTED_PROXIES` to its addresses (comma-separated IPs or CIDRs, e.g. `10.0.0.0/8,::1`) so logs show the real client IP. For requests from those addresses the client is taken from `X-Forwarded-For` (the rightmost entry that isn't a trusted proxy) or `X-Real-IP`; the headers are ignored from anyone else, so they can't be spoofed.

The unit position history is kept forever unless `POSITION_HISTORY_RETENTION` is set to a duration (e.g. `720h` for 30 days); older positions are then deleted hourly, except each unit's newest one.

| Variable | Default | Description |
|---|---|---|
| `ADDR` | `:8080` | Listen address |
| `DATABASE_URL` | required | PostgreSQL connection string, e.g. `postgres://app:app@localhost:5432/app?sslmode=disable` |
| `INSTANCE_NAME` | empty | Deployment name in the title and header |
| `LOG_LEVEL` | `info` | Minimum log level: `debug`, `info`, `warn` or `error` |
| `LOG_FORMAT` | `json` | Log output format: `json` or `text` |
| `KEYS_DIR` | `./data/keys` | Server UUID and RSA key pair for sync |
| `TRUSTED_PROXIES` | empty | IPs/CIDRs of reverse proxies whose `X-Forwarded-For`/`X-Real-IP` name the client |
| `CORS_ALLOWED_ORIGINS` | empty (same-origin only) | Origins of other web apps allowed to call the API |
| `AUDIT_LOG_RETENTION` | `0` | How long audit log entries are kept, e.g. `2160h`; `0` keeps them forever |
| `POSITION_HISTORY_RETENTION` | `0` | How long positions are kept, `0` forever; each unit's newest one always stays |
| `OIDC_ISSUER` | required | The OpenID Connect provider (issuer URL) the web UI signs in at |
| `OIDC_CLIENT_ID` | required | The public client the web UI signs in with. Also the audience of back-channel logout tokens |
| `OIDC_AUDIENCE` | the value of `OIDC_CLIENT_ID` | The one audience the access tokens of `OIDC_ISSUER` and `OIDC_TRUSTED_ISSUERS` must carry |
| `OIDC_SCOPES` | `openid profile email offline_access` | Space-separated scopes the web UI asks for |
| `OIDC_GROUPS_CLAIM` | `groups` | Claim the group membership and `ADMIN_GROUP` are read from |
| `OIDC_TRUSTED_ISSUERS` | empty | Comma-separated issuers of other applications whose access tokens (for `OIDC_AUDIENCE`) get full access |
| `OIDC_READONLY_ISSUERS` | empty | Comma-separated issuers whose access tokens, for any audience, may only make GET and HEAD requests, never on admin routes. In the TMD stack, Universam's (the SPA's) |
| `OIDC_DISCOVERY_TIMEOUT` | `15s` | How long the discovery of every issuer at startup may take |
| `ADMIN_GROUP` | empty | Group whose members are administrators |
| `OIDC_LOGOUT_RETENTION` | `24h` | How long a back-channel logout is remembered; longer than the provider's access tokens live |
| `AMQP_LOGOUT_EXCHANGE` | `oidc.logout` | Fanout exchange the back-channel logouts are shared on |
| `AMQP_LOGOUT_QUEUE` | `oidc.logout.units` | This service's queue on it, shared by its instances |
| `AMQP_URL` | empty (off) | RabbitMQ for service discovery and sharing back-channel logouts |
| `SERVICE_DISCOVERY_SECRET` | empty (off) | Secret shared by the TMD services, at least 32 bytes |
| `SERVICE_URL` | empty | URL the other services reach this server at, e.g. `http://units:8080` |
| `SERVICE_TOKEN_CLIENTS` | `api` | Services that get an API token over service discovery |
| `SERVICE_TOKEN_TTL` | `168h` | Lifetime of those tokens (at least `1h`) |
| `SERVICE_ANNOUNCE_INTERVAL` | `1m` | How often the server announces itself |

Behind a reverse proxy, see [docs/REVERSE-PROXY.md](docs/REVERSE-PROXY.md) for `TRUSTED_PROXIES` and what the proxy must do.

### Service discovery

With `AMQP_URL` and `SERVICE_DISCOVERY_SECRET` (shared by the TMD services, at least 32 bytes) set, the server announces itself at `SERVICE_URL` (e.g. `http://units:8080`) on the RabbitMQ topic exchange `tmd.services` every `SERVICE_ANNOUNCE_INTERVAL` (default `1m`), and hands API tokens to the services listed in `SERVICE_TOKEN_CLIENTS` (default `api`): the TMD API finds the units server this way, without a hand-made token. Requests and replies are signed with the secret, and the token travels encrypted. Each token acts as the account `service:<client>` (created on first use; not an administrator, and not linked to the provider, so nobody can sign in as it), lasts `SERVICE_TOKEN_TTL` (default `168h`) and replaces the token that instance of the service had before (named `auto:<instance>` among the service account's tokens). Issued tokens appear in the audit log. Deleting the account ends its tokens; the service gets a new one on its next 401. The protocol comes from tmd-kit's `servicebus`, shared with the other TMD services.

### Alarms

Other systems, such as a dispatch system, alarm a unit with `POST /api/units/{id}/alarms`, authenticated like any API client (an API token, for instance a service account's, or an OIDC access token). An alarm needs coordinates (`lat`, `lon`) and a `title`; an `address`, free-text `details` (line breaks allowed), a `referenceId` (the sender's own ID, e.g. the incident number) and the `timestamp` it was raised (default: now) are optional. Alarms are kept as a history per unit and need no acknowledgement. The `referenceId` is unique per unit: sending an alarm with it again updates that alarm instead of adding another, so senders can resend and correct alarms safely.

Each alarm is pushed on the unit event stream as `{type: "alarm", id: <unit id>, alarm}`; the UI then shows it in a notification, under **Alarms** on the Units page, and as an orange pin while the unit's track is shown on the map. Alarms are deleted with their unit, and are not synced: an alarm sent to a mirrored unit stays on the instance that received it. Receiving and updating alarms is recorded in the audit log (`unit.alarm_create`, `unit.alarm_update`), without the coordinates.

### Audit log

Administrators can see who created, changed or deleted which users, API tokens, API keys, sync remotes and units, on the Audit log page or at `GET /api/audit-log`. A unit's position is never recorded, including removing it, since the position history already covers it; an update that changes only the position leaves no entry. Entries are kept forever unless `AUDIT_LOG_RETENTION` is set to a duration (e.g. `2160h` for 90 days); older entries are then deleted hourly.

## API

The full API is described in [`api/openapi.yaml`](api/openapi.yaml) (OpenAPI 3.1).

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
| GET    | `/api/health`      | Deprecated liveness check; use `/health` |

## License

Copyright (C) 2026 Nils Witt

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, version 3 of the License.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for more details.

You should have received a copy of the GNU General Public License along with this program. If not, see <https://www.gnu.org/licenses/>. The full text is in [LICENSE](LICENSE) and [COPYING](COPYING).
