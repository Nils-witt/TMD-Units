# TMD-Units (tmd-units)

The TMD units server (module `nilswitt.dev/tmd-units`, binary `units`): a Go web server (net/http + pgx + PostgreSQL, migrated with goose) with JWT-based login (`Authorization: Bearer` tokens backed by revocable server-side sessions). The UI in `frontend/` (Vite + React, MUI, React Router, TanStack Query, i18next with English and German) follows the structure of [TMD-Tiles](https://github.com/Nils-witt/TMD-Tiles)'s frontend and is built and embedded into the Go binary.

In the TMD stack it is the units server of Universam: the [TMD-API](https://github.com/Nils-witt/TMD-API) follows its units' FMS statuses and positions, and dispatch systems alarm units through it. To run it behind a reverse proxy (TLS, forwarded headers, WebSockets, rate limiting), see [docs/REVERSE-PROXY.md](docs/REVERSE-PROXY.md).

## Features

- **Units** with a name, tactical name and symbol, live **positions** (with a position history) and an **FMS status** (0-9). FMS 0, 5 and 9 are **status requests** that wait to be acknowledged instead of changing the status.
- **Alarms** sent to a unit by other systems (e.g. a dispatch system), kept as a history and pushed live.
- **Live updates** of every unit change over a WebSocket (`/api/units/events`).
- **CSV import and export** of units.
- **Map** of the units (MapLibre; OpenStreetMap or any style an administrator sets).
- **Sync between instances**: mirror the units of other instances, signed with each instance's key pair.
- **Users**: local accounts and OpenID Connect SSO with group sync and an admin group; API tokens, RS256 API keys and OIDC access tokens for API clients.
- **Service discovery** over RabbitMQ: hands the TMD API its token automatically.
- **Audit log** of sign-ins and changes, with optional retention.
- **Web UI** embedded in the binary, in English and German.

## Dependencies

| Dependency | Required | Used for |
|---|---|---|
| PostgreSQL | yes | Units, positions, alarms, users, tokens, sync remotes, audit log |
| Disk (`KEYS_DIR`) | yes | The instance's sync identity (server UUID and RSA key pair) |
| OpenID Connect provider (Keycloak, Authentik, ...) | no | SSO sign-in, group sync, accepting other apps' access tokens |
| RabbitMQ | no | Service discovery for the TMD services |
| Other TMD units server instances | no | Sync remotes |

Clients in the TMD stack: the [TMD-API](https://github.com/Nils-witt/TMD-API) reads the units with a service token, and other web apps (e.g. MapExplorer) can call the API from the browser.

## Quick start

```sh
cp .env.example .env                                # local settings; go run reads .env
docker compose up -d postgres                       # start Postgres (the DATABASE_URL in .env.example)
npm --prefix frontend ci && npm --prefix frontend run build   # build the UI that go:embed picks up
ADMIN_PASSWORD=change-me go run ./cmd/units         # run on :8080
```

On startup, if no account is an administrator (on first start, or after SSO group sync revoked the role from everyone), a local administrator is created from `ADMIN_USERNAME` (default `admin`) and `ADMIN_PASSWORD`. Existing accounts are never promoted: if `ADMIN_USERNAME` is taken, the server logs a warning and you need to pick an unused name. With SSO configured, `ADMIN_PASSWORD` is optional: without it no local account is created, and administrators come from `OIDC_ADMIN_GROUP` (see below); if that isn't set either, the server logs a warning that nobody can manage users. Without SSO, startup fails if there is no administrator and no `ADMIN_PASSWORD`.

On startup the server also migrates the database: the versioned migrations in `internal/infrastructure/postgres/migrations` run with [goose](https://github.com/pressly/goose), and instances starting together wait for the one migrating. A database the GORM releases created is adopted as it is, if the last GORM release has run on it; see [Upgrading](docs/UPGRADING.md).

## Users and SSO

Administrators manage accounts on the **Users** page: create local accounts (passwords of 8 characters up to 72 bytes, bcrypt's limit), grant or revoke the administrator role, reset passwords and delete accounts. Resetting a password or deleting an account ends that user's sessions. Administrators can't remove their own role or delete their own account.

SSO uses OpenID Connect (authorization code flow with PKCE) and works with any compliant provider (Keycloak, Authentik, Entra ID, Google, Dex, …). Set `OIDC_ISSUER_URL`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` and `OIDC_REDIRECT_URL`, and register the redirect URL (`https://<host>/api/auth/oidc/callback`) at the provider. The login page then shows a "Sign in with `OIDC_DISPLAY_NAME`" button.

The first SSO sign-in creates an account linked to the provider's subject (`sub` claim), named after the `preferred_username` claim (or the email, or the subject). New SSO accounts are not administrators and have no password; an administrator can promote them or set a password to also allow password sign-in. Anyone who can sign in at the provider gets an account, so restrict access to the client at the provider if needed.

Groups are synced from the provider: every SSO sign-in reads the user's groups from the `OIDC_GROUPS_CLAIM` claim (default `groups`; from the ID token, or from the userinfo endpoint if the ID token lacks it), creates groups seen for the first time and makes the user a member of exactly those groups. A user without the claim ends up in no groups. Groups are kept after their last member leaves. Administrators see them on the read-only **Groups** page and as chips on the **Users** page.

To manage administrators at the provider too, set `OIDC_ADMIN_GROUP` to a group name: members of that group get the administrator role at sign-in, and everyone else loses it. The Users page then locks the role of SSO accounts; local accounts are unaffected. Group changes at the provider take effect at the user's next sign-in, not in running sessions. Some providers only send groups when asked for them: set `OIDC_EXTRA_SCOPES` (e.g. `groups` for Dex), or add a groups mapper to the client (Keycloak).

### Using OIDC access tokens with the API

Set `OIDC_ACCESS_TOKEN_AUDIENCE` to let API clients send a JWT access token from the provider directly as `Authorization: Bearer <access token>` (or as the WebSocket subprotocol token), without signing in through the browser first. It takes a single audience, which the token's `aud` must contain — e.g. the client id, or a dedicated API audience configured at the provider (for Keycloak, add an "Audience" mapper to the client scope).

Tokens are trusted from the SSO provider above (if configured) and from every issuer listed in `OIDC_ACCESS_TOKEN_ISSUERS` (comma-separated issuer URLs, each discovered at startup via its `/.well-known/openid-configuration`). Additional issuers work without SSO sign-in being configured at all. A token must name one of these issuers in `iss`, be signed with one of that issuer's published keys (its JWKS), and be unexpired; ID tokens are rejected, and so are opaque (non-JWT) access tokens.

The token's subject resolves to an account the same way an SSO sign-in does, creating one on first use. Accounts are keyed by `sub` alone, not by issuer, so the same subject arriving via the SSO provider or any additional issuer is one account. **Only trust issuers that share one subject namespace** (e.g. the same identity provider reachable under several issuer URLs): any trusted issuer can act as any account whose `sub` it can put into a token. If several accounts are already linked to the same subject, the oldest one is used. Groups (and, with `OIDC_ADMIN_GROUP`, the administrator role) are synced from the token's `OIDC_GROUPS_CLAIM` claim only if the access token carries it. A verified token is reused for up to a minute before it is checked again.

## Syncing units between instances

An instance can mirror the units of other instances ("sync remotes"), the same way [TMD-Tiles](https://github.com/Nils-witt/TMD-Tiles) mirrors maps. Mirrored units keep their IDs, show which instance they come from, and can only be changed there: editing, moving or deleting one locally is refused with `409 Conflict`. Their position history is recorded locally as positions arrive. Their status requests (FMS 0, 5 and 9, which wait to be acknowledged instead of changing the status) are mirrored with them; acknowledging one on the mirror acknowledges it on the instance it comes from, as the user the mirror syncs as, and the change comes back through sync.

Each instance has a persistent identity in `KEYS_DIR` (default `./data/keys`), created on first start: a server UUID (`server.uuid`, a UUIDv7; an older random UUID is replaced on start, see [Upgrading](docs/UPGRADING.md)) and a 4096-bit RSA key pair (`server.key`, `server.pub`). Keep this directory on persistent storage (in Docker, mount a volume and set `KEYS_DIR`, e.g. `/data/keys`): a new identity has to be registered again on every remote.

To let instance B sync from instance A:

1. On B, open **Sync** and copy the server UUID and public key.
2. On A, open **Users**, pick (or create) a user allowed to read units, and add them under **API keys**: the key ID is B's server UUID, the public key B's.
3. On B, under **Sync**, add A with its URL (e.g. `https://units-a.example.com`).

B then lists A's units right away and every poll interval ("full sync"), and follows A's unit event stream in between, so changes arrive within about a second. Every request is signed with a fresh RS256 JWT (valid 5 minutes, `kid` = B's server UUID) that A checks against the registered public key; A accepts such tokens for up to an hour of lifetime. Units A lists that B has itself (e.g. when both sync from each other) are left alone. A unit that disappears from A is deleted on B; deleting the remote on B keeps its units as ordinary local units. The **Sync** page shows each remote's last full sync and a log of recent activity (kept in memory only).

## Development

Run the Go server (`go run ./cmd/units`) and, in another terminal, `npm --prefix frontend run dev`. Vite serves the UI with hot reload on http://localhost:5173 and proxies `/api` to `:8080`.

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

See `.env.example`. Set `JWT_SECRET` to a random string of at least 32 bytes (e.g. `openssl rand -base64 48`) so sign-ins survive restarts; without it the server signs tokens with a random key per start. Set `COOKIE_SECURE=true` when serving over HTTPS (it guards the short-lived SSO sign-in cookie).

Set `INSTANCE_NAME` to label the deployment (e.g. `Kreis Nord`); it replaces the product name in the page title, header and login page.

The map shows OpenStreetMap by default. Administrators can switch it to any MapLibre style on the Settings page (e.g. basemap.de's `https://sgx.geodatenzentrum.de/gdz_basemapde_vektor/styles/bm_web_col.json`); it is stored in the database and applies to all users. The Content-Security-Policy then also allows the style URL's origin, so the style's tiles, sprites and fonts must come from that same origin. During `npm run dev`, `VITE_MAP_STYLE_URL` (e.g. in `frontend/.env.local`) overrides the setting.

To let other web apps (such as [MapExplorer](https://github.com/Nils-witt/MapExplorer)) use the API from the browser, set `CORS_ALLOWED_ORIGINS` to their origins, comma-separated (e.g. `https://maps.example.com,http://localhost:5173`). The API then answers CORS requests from them; everyone else stays same-origin only. (The unit event WebSocket doesn't check the origin at all.) Write each origin as the browser sends it: scheme and host, a port only if it's not the default. Wildcards are rejected. Those apps authenticate with bearer tokens only (credentialed requests aren't allowed), typically OIDC access tokens from their own sign-in, so also configure `OIDC_ACCESS_TOKEN_AUDIENCE` (and `OIDC_ACCESS_TOKEN_ISSUERS` if their provider isn't the SSO provider above) to accept those tokens.

Behind a reverse proxy, set `TRUSTED_PROXIES` to its addresses (comma-separated IPs or CIDRs, e.g. `10.0.0.0/8,::1`) so logs show the real client IP. For requests from those addresses the client is taken from `X-Forwarded-For` (the rightmost entry that isn't a trusted proxy) or `X-Real-IP`; the headers are ignored from anyone else, so they can't be spoofed. Password sign-in is throttled per client IP and per username: after 10 failures within 15 minutes, further attempts get `429 Too Many Requests` with a `Retry-After` header until the oldest failure is 15 minutes old, so set `TRUSTED_PROXIES` behind a proxy, or every client shares the proxy's budget.

The unit position history is kept forever unless `POSITION_HISTORY_RETENTION` is set to a duration (e.g. `720h` for 30 days); older positions are then deleted hourly, except each unit's newest one.

| Variable | Default | Description |
|---|---|---|
| `ADDR` | `:8080` | Listen address |
| `DATABASE_URL` | required | PostgreSQL connection string, e.g. `postgres://app:app@localhost:5432/app?sslmode=disable` |
| `SESSION_TTL` | `24h` | How long a sign-in lasts |
| `JWT_SECRET` | random per start | Signs the sign-in tokens, at least 32 bytes |
| `COOKIE_SECURE` | `false` | Mark the SSO sign-in cookie HTTPS-only; `true` behind HTTPS |
| `INSTANCE_NAME` | empty | Deployment name in the title, header and login page |
| `LOG_LEVEL` | `info` | Minimum log level: `debug`, `info`, `warn` or `error` |
| `LOG_FORMAT` | `json` | Log output format: `json` or `text` |
| `KEYS_DIR` | `./data/keys` | Server UUID and RSA key pair for sync |
| `TRUSTED_PROXIES` | empty | IPs/CIDRs of reverse proxies whose `X-Forwarded-For`/`X-Real-IP` name the client |
| `CORS_ALLOWED_ORIGINS` | empty (same-origin only) | Origins of other web apps allowed to call the API |
| `AUDIT_LOG_RETENTION` | `0` | How long audit log entries are kept, e.g. `2160h`; `0` keeps them forever |
| `POSITION_HISTORY_RETENTION` | `0` | How long positions are kept, `0` forever; each unit's newest one always stays |
| `ADMIN_USERNAME` | `admin` | Local administrator created when nobody is one |
| `ADMIN_PASSWORD` | empty | Its password; required without SSO when there is no administrator |
| `OIDC_ISSUER_URL` | empty (SSO off) | SSO provider; SSO takes all four `OIDC_ISSUER_URL`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` and `OIDC_REDIRECT_URL` |
| `OIDC_CLIENT_ID` | empty | Client ID at the provider |
| `OIDC_CLIENT_SECRET` | empty | Client secret |
| `OIDC_REDIRECT_URL` | empty | `<public URL>/api/auth/oidc/callback`, registered at the provider |
| `OIDC_DISPLAY_NAME` | `SSO` | Label of the SSO button |
| `OIDC_GROUPS_CLAIM` | `groups` | Claim listing the user's groups |
| `OIDC_ADMIN_GROUP` | empty | Group whose members are administrators (synced at each sign-in) |
| `OIDC_EXTRA_SCOPES` | empty | Extra scopes to request, e.g. `groups` for Dex |
| `OIDC_ACCESS_TOKEN_AUDIENCE` | empty (off) | Accept OIDC access tokens whose `aud` holds this audience (a single one) |
| `OIDC_ACCESS_TOKEN_ISSUERS` | empty | Further issuers whose access tokens are accepted |
| `AMQP_URL` | empty (off) | RabbitMQ for service discovery |
| `SERVICE_DISCOVERY_SECRET` | empty (off) | Secret shared by the TMD services, at least 32 bytes |
| `SERVICE_URL` | empty | URL the other services reach this server at, e.g. `http://units:8080` |
| `SERVICE_TOKEN_CLIENTS` | `api` | Services that get an API token over service discovery |
| `SERVICE_TOKEN_TTL` | `168h` | Lifetime of those tokens (at least `1h`) |
| `SERVICE_ANNOUNCE_INTERVAL` | `1m` | How often the server announces itself |

Behind a reverse proxy, see [docs/REVERSE-PROXY.md](docs/REVERSE-PROXY.md) for `TRUSTED_PROXIES`, `COOKIE_SECURE` and what the proxy must do.

### Service discovery

With `AMQP_URL` and `SERVICE_DISCOVERY_SECRET` (shared by the TMD services, at least 32 bytes) set, the server announces itself at `SERVICE_URL` (e.g. `http://units:8080`) on the RabbitMQ topic exchange `tmd.services` every `SERVICE_ANNOUNCE_INTERVAL` (default `1m`), and hands API tokens to the services listed in `SERVICE_TOKEN_CLIENTS` (default `api`): the TMD API finds the units server this way, without a hand-made token. Requests and replies are signed with the secret, and the token travels encrypted. Each token acts as the account `service:<client>` (created on first use; not an administrator, no password, so nobody can sign in as it), lasts `SERVICE_TOKEN_TTL` (default `168h`) and replaces the token that instance of the service had before. Issued tokens appear in the audit log. Deleting the account ends its tokens; the service gets a new one on its next 401. The protocol comes from tmd-kit's `servicebus`, shared with the other TMD services.

### Alarms

Other systems, such as a dispatch system, alarm a unit with `POST /api/units/{id}/alarms`, authenticated like any API client (an API token, an OIDC access token or a service token). An alarm needs coordinates (`lat`, `lon`) and a `title`; an `address`, free-text `details` (line breaks allowed), a `referenceId` (the sender's own ID, e.g. the incident number) and the `timestamp` it was raised (default: now) are optional. Alarms are kept as a history per unit and need no acknowledgement. The `referenceId` is unique per unit: sending an alarm with it again updates that alarm instead of adding another, so senders can resend and correct alarms safely.

Each alarm is pushed on the unit event stream as `{type: "alarm", id: <unit id>, alarm}`; the UI then shows it in a notification, under **Alarms** on the Units page, and as an orange pin while the unit's track is shown on the map. Alarms are deleted with their unit, and are not synced: an alarm sent to a mirrored unit stays on the instance that received it. Receiving and updating alarms is recorded in the audit log (`unit.alarm_create`, `unit.alarm_update`), without the coordinates.

### Audit log

Administrators can see who signed in (and who failed to), and who created, changed or deleted which users, API tokens, API keys, sync remotes and units, on the Audit log page or at `GET /api/audit-log`. A unit's position is never recorded, including removing it, since the position history already covers it; an update that changes only the position leaves no entry. Entries are kept forever unless `AUDIT_LOG_RETENTION` is set to a duration (e.g. `2160h` for 90 days); older entries are then deleted hourly.

## API

The full API is described in [`api/openapi.yaml`](api/openapi.yaml) (OpenAPI 3.1).

| Method | Path               | Description                          |
|--------|--------------------|--------------------------------------|
| POST   | `/api/auth/login`  | `{username, password}` → `{token, tokenType, expiresAt, user}` |
| POST   | `/api/auth/logout` | Ends the session                     |
| GET    | `/api/auth/me`     | Current user (401 if logged out)     |
| GET    | `/api/auth/methods` | `{oidc, oidcName}`: sign-in options |
| GET    | `/api/auth/oidc/login?redirect=/path` | Starts SSO (browser navigation) |
| GET    | `/api/auth/oidc/callback` | SSO redirect target          |
| GET    | `/api/users`       | List users (admin)                   |
| POST   | `/api/users`       | `{username, password, isAdmin}` (admin) |
| PUT    | `/api/users/{id}`  | `{isAdmin, password?}` (admin)       |
| DELETE | `/api/users/{id}`  | Delete user (admin)                  |
| GET    | `/api/users/{id}/api-keys` | List the user's API keys (admin) |
| POST   | `/api/users/{id}/api-keys` | `{id, name, publicKeyPem}`: register a public key (admin) |
| DELETE | `/api/users/{id}/api-keys/{keyId}` | Delete an API key (admin) |
| GET    | `/api/users/{id}/tokens` | List the user's API tokens (admin) |
| POST   | `/api/users/{id}/tokens` | Issue an API token (admin) |
| DELETE | `/api/users/{id}/tokens/{tokenId}` | Revoke an API token (admin) |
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
