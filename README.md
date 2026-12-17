# TMD-Units (tmd-units)

The TMD units server (module `nilswitt.dev/tmd-units`, binary `units`): a Go web server (net/http + pgx + PostgreSQL, migrated with goose) where everyone signs in at an OpenID Connect provider: the web UI does so itself (oidc-client-ts) and sends the provider's access tokens as `Authorization: Bearer` tokens. The UI in `frontend/` (Vite + React, MUI, React Router, TanStack Query, MapLibre; see [`frontend/README.md`](frontend/README.md)) uses the TMD SPA's tooling and is built and embedded into the Go binary.

In the TMD stack it is the units server of Universam: the [TMD-API](https://github.com/Nils-witt/TMD-API) follows its units' FMS statuses and positions, and dispatch systems alarm units through it. To run it behind a reverse proxy (TLS, forwarded headers, WebSockets, rate limiting), see [docs/REVERSE-PROXY.md](docs/REVERSE-PROXY.md). Sign-in and tokens are in [docs/AUTH.md](docs/AUTH.md); sync, alarms, the audit log and the routes in [docs/DOMAIN.md](docs/DOMAIN.md). To upgrade from an earlier release, see [docs/UPGRADING.md](docs/UPGRADING.md).

To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Features

- **Units** with a name, tactical name and symbol, live **positions** (with a position history) and an **FMS status** (0-9). FMS 0, 5 and 9 are **status requests** that wait to be acknowledged instead of changing the status.
- **Alarms** sent to a unit by other systems (e.g. a dispatch system), kept as a history and pushed live ([Alarms](docs/DOMAIN.md#alarms)).
- **Live updates** of every unit change over a WebSocket (`/api/units/events`).
- **CSV import and export** of units.
- **Map** of the units (MapLibre; OpenStreetMap or any style an administrator sets).
- **Sync between instances**: mirror the units of other instances, signed with each instance's key pair ([Syncing units](docs/DOMAIN.md#syncing-units-between-instances)).
- **Users** from an OpenID Connect provider, with group sync and an admin group; API tokens (for users and service accounts) and RS256 API keys for API clients, and the access tokens of other trusted applications ([docs/AUTH.md](docs/AUTH.md)).
- **Service discovery** over RabbitMQ: hands the TMD API its token automatically ([Service discovery](#service-discovery)).
- **Audit log** of changes, with optional retention ([Audit log](docs/DOMAIN.md#audit-log)).
- **Web UI** embedded in the binary, in English.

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

The server needs an OpenID Connect provider: it refuses to start without `OIDC_ISSUER` and `OIDC_CLIENT_ID`, and it reaches the provider at startup. Set `ADMIN_GROUP` to a group whose members become administrators with their next request; how to register the client and how accounts, groups and tokens work is in [docs/AUTH.md](docs/AUTH.md).

On startup the server also migrates the database: the versioned migrations in `internal/infrastructure/postgres/migrations` run with [goose](https://github.com/pressly/goose), and instances starting together wait for the one migrating. A database the GORM releases created is adopted as it is, if the last GORM release has run on it; see [Upgrading](docs/UPGRADING.md).

## Configuration

The server reads its configuration from environment variables, and from a `.env` file in the working directory if there is one (real environment variables take precedence). The `Config` struct in [`internal/config`](internal/config) defines them, and the server refuses to start when a value is missing or invalid. [`.env.example`](.env.example) lists every variable; a test keeps it and the table below in step with `Config`.

Variables of earlier versions that are no longer read (`ADDR`, `ADMIN_USERNAME`, `ADMIN_PASSWORD`, `SESSION_TTL`, `COOKIE_SECURE`, `JWT_SECRET`, `OIDC_ISSUER_URL`, `OIDC_CLIENT_SECRET`, `OIDC_REDIRECT_URL`, `OIDC_DISPLAY_NAME`, `OIDC_ADMIN_GROUP`, `OIDC_EXTRA_SCOPES`, `OIDC_ACCESS_TOKEN_AUDIENCE`, `OIDC_ACCESS_TOKEN_ISSUERS`) are logged as a warning at startup, with what replaced them.

Set `INSTANCE_NAME` to label the deployment (e.g. `Kreis Nord`); it replaces the product name in the header. The browser tab title names the page and the application, as in every TMD UI: `Units - Units - TMD`.

The map shows OpenStreetMap by default. Administrators can switch it to any MapLibre style on the Settings page (e.g. basemap.de's `https://sgx.geodatenzentrum.de/gdz_basemapde_vektor/styles/bm_web_col.json`); it is stored in the database and applies to all users. The Content-Security-Policy then also allows the style URL's origin, so the style's tiles, sprites and fonts must come from that same origin. During `npm run dev`, `VITE_MAP_STYLE_URL` (e.g. in `frontend/.env.local`) overrides the setting.

To let other web apps (such as [MapExplorer](https://github.com/Nils-witt/MapExplorer)) use the API from the browser, set `CORS_ALLOWED_ORIGINS` to their origins, comma-separated (e.g. `https://maps.example.com,http://localhost:5173`). The API then answers CORS requests from them; everyone else stays same-origin only. (The unit event WebSocket doesn't check the origin at all.) Write each origin as the browser sends it: scheme and host, a port only if it's not the default. Wildcards are rejected. Those apps authenticate with bearer tokens only (credentialed requests aren't allowed), typically access tokens from their own sign-in: list their issuers in `OIDC_TRUSTED_ISSUERS` or `OIDC_READONLY_ISSUERS` to accept those tokens.

Behind a reverse proxy, set `TRUSTED_PROXIES` to its addresses (comma-separated IPs or CIDRs, e.g. `10.0.0.0/8,::1`) so logs show the real client IP. For requests from those addresses the client is taken from `X-Forwarded-For` (the rightmost entry that isn't a trusted proxy) or `X-Real-IP`; the headers are ignored from anyone else, so they can't be spoofed.

The unit position history is kept forever unless `POSITION_HISTORY_RETENTION` is set to a duration (e.g. `720h` for 30 days); older positions are then deleted hourly, except each unit's newest one.

| Variable | Default | Description |
|---|---|---|
| `HTTP_ADDR` | `:8080` | Listen address |
| `DATABASE_URL` | required | PostgreSQL connection string, e.g. `postgres://app:app@localhost:5432/app?sslmode=disable` |
| `INSTANCE_NAME` | empty | Deployment name in the header |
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
./actions.sh           # the CI workflow's jobs, locally, without release or deploy (-l lists them)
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
| UI (only when `frontend/` changed) | oxlint, Prettier on the staged UI files, `tsc -b` and vitest |

Run the checks without committing via `./.githooks/pre-commit`, and skip them once with `git commit --no-verify`.

### CI

`.github/workflows/ci.yaml` runs on pushes to `main` and on pull requests: `go mod verify`, a `go mod tidy` check, the build, `go test -race -shuffle=on` with the database tests against a PostgreSQL service, golangci-lint, govulncheck, the UI's format check, lint, tests and build, and a check that the shared section of `CLAUDE.md` matches the TMD root's copy (read with the Actions secret `TMD_ROOT_TOKEN`; Dependabot runs skip it). CodeQL scans the Go and TypeScript code. The Docker workflow builds the image on pull requests too and scans it with Trivy; fixable HIGH and CRITICAL findings fail it. Dependabot (`.github/dependabot.yaml`) opens daily updates for Go modules, npm packages, GitHub Actions and the Docker base images.

## Releasing

Releases are built with [GoReleaser](https://goreleaser.com) (`.goreleaser.yaml`). Pushing a `v*` tag runs `.github/workflows/release.yaml`, which builds the UI, cross-compiles the server for Linux, macOS and Windows (amd64 and arm64), and publishes the archives to a GitHub release. The Docker workflow pushes the scanned image to `ghcr.io/nils-witt/tmd-units` with the semver tags and `latest`; pushes to `main` publish the `main` tag. The version is stamped into the binary and logged at startup.

Try a local build without publishing with `goreleaser release --snapshot --clean` (output in `dist/`).

## License

Copyright (C) 2026 Nils Witt

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, version 3 of the License.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for more details.

You should have received a copy of the GNU General Public License along with this program. If not, see <https://www.gnu.org/licenses/>. The full text is in [LICENSE](LICENSE) and [COPYING](COPYING).
