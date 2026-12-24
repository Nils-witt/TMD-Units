# TMD-Units (tmd-units)

The units server of Universam: units with FMS status, status requests, positions with history, notifications about missions, positions from tracking apps (OsmAnd protocol), users and groups from an OpenID Connect provider, and sync between instances. A React UI is embedded in the binary.

<!-- BEGIN TMD SHARED: identical in every TMD repository's CLAUDE.md; change it in all of them at once. -->
## TMD: shared instructions

This section is the same in the CLAUDE.md of every TMD repository: the TMD root (the deployment), `kit/`, `api/`, `frontend/`, `Tiles/`, `address-serv/`, `address-collectors/` and `unitsServe/`. The project's own notes follow it.

### Required skills

- **Go** (any Go coding, review, debugging, troubleshooting or setup task): load `golang-how-to` first, which picks the other Go skills a task needs. Also load these at the start of every Go task, whether or not the task mentions them:
  `golang-code-style`, `golang-naming`, `golang-documentation`, `golang-error-handling`, `golang-safety`, `golang-security`, `golang-testing`, `golang-modernize`, `golang-design-patterns`, `golang-data-structures`, `golang-database`, `golang-troubleshooting`, `golang-continuous-integration`.
  They come from `samber/cc-skills-golang` (`<repo>:<skill>` where a repo vendors them in `.claude/skills/`, pinned by `skills-lock.json`).
- **React / TypeScript** (the SPA in `frontend/`, and the UIs embedded in the tile server, address-serv and the units server under their `frontend/`): load `vercel-react-best-practices` for any React code, and `web-design-guidelines` when building or reviewing UI.
- **Security** (a security review or audit, or a change to auth, tokens, sessions, CORS or proxy trust): load `security-audit`, in addition to `golang-security` for Go.

### The stack

| Directory             | Repository         | What                                                                        |
| --------------------- | ------------------ | --------------------------------------------------------------------------- |
| `./` (TMD)            | TMD                | Deployment: `compose.yaml`, `.env.example`, `docs/` (reverse proxy, backup) |
| `kit/`                | TMD-Kit            | tmd-kit: the Go packages every service shares (`nilswitt.dev/tmd-kit`)      |
| `api/`                | TMD-API            | Universam's API (Go, clean architecture, PostgreSQL)                        |
| `frontend/`           | TMD-SPA            | Universam's SPA (Vite, React 19, TypeScript)                                |
| `Tiles/`              | TMD-Tiles          | tileserve-go: map tiles, geo objects, layers (Go + embedded React UI)       |
| `address-serv/`       | TMD-Address        | Addresses, geo objects, suggestions, collectors (Go + embedded React UI)    |
| `address-collectors/` | address-collectors | Collector executables for address-serv (Go standard library only)           |
| `unitsServe/`         | TMD-Units          | go-unit-mangement: units, FMS status, positions (Go + embedded React UI)    |

Each directory is its own Git repository with its own `main`. The TMD root does not track the others (they show as untracked there), so commit in the repository you changed. How the services depend on each other is in the TMD root's `docs/external/dependencies.md`.

### Working rules

- Commit messages carry no `Co-Authored-By` or other Claude/AI attribution trailers.
- Keep the docs true in the same change: this repository's `CLAUDE.md` (and any nested `CLAUDE.md`), `README.md`, `docs/` and the API spec it serves. A new or renamed environment variable, port or service URL also goes into the TMD root's `compose.yaml`, `.env.example` and `docs/`. A changed public path or header also goes into this repository's reverse-proxy guide and the TMD root's (`docs/external/reverse-proxy.md`).
- Contracts between repositories: when you change one side, check the other.
  - Service discovery (`servicebus`, RabbitMQ topic exchange `tmd.services`), OIDC back-channel logouts (`logoutbus`, fanout exchange `oidc.logout`) and user events (`userbus`, fanout exchange `tmd.users`) live in tmd-kit, whose contract tests pin their wire formats. Services that have not adopted tmd-kit yet keep their own copies of servicebus and logoutbus: those must stay compatible with tmd-kit's.
  - Static API and MCP tokens (`tmd_<service>_<kind>_…`), their tables and routes come from tmd-kit `tokens`.
  - The SPA calls the API, address-serv (`/api/suggest/*`) and the tile server directly.
  - Collectors implement address-serv's `docs/collectors/contract.md`.
- Comments explain why. Don't restate names.
- Before reporting work as done, run the repository's lint and tests (commands below). Tests that need PostgreSQL, Redis or RabbitMQ are skipped without their environment variable (in the API, without Docker, which they start containers in). Say so when they did not run.

<!-- END TMD SHARED -->

## This repository

- `cmd/units` is the command (module `nilswitt.dev/tmd-units`, binary `units`): `main.go` reads the configuration (`internal/config`: a caarlos0/env struct, from environment variables and an optional `.env`), opens the database, runs the sync manager and serves `internal/delivery/http`. `discovery.go` wires service discovery (tmd-kit `servicebus`), `auth.go` the provider (tmd-kit `oidcauth`) and back-channel logouts (tmd-kit `logout` and `logoutbus`). Logging (`LOG_LEVEL`, `LOG_FORMAT`), the probes `/health`, `/ready` and `/api/status` and the `units healthcheck` subcommand come from tmd-kit `logging` and `health`.
- Build metadata comes from tmd-kit `buildinfo` (`-X nilswitt.dev/tmd-kit/buildinfo.{Version,Commit,BuildTime}`, set by the Makefile, the Dockerfile and GoReleaser); `GET /api/version` serves it.
- `internal/delivery/http` (imported as `httpdelivery`): the route table on one Gin engine (`routes.go`), with the handlers, one file per resource, plus CORS, trusted proxies and the SPA fallback. Handlers stay plain `http.HandlerFunc`s that read `r.PathValue`: register them through the `routeGroup` helpers in `gin.go` (`get` also answers HEAD), in the group whose auth they need (`public`, `authed` or `admin`), not as `gin.Context` handlers. Unknown `/api/` paths, and known ones with another method, get a JSON 404 from the `NoRoute` fallback, which serves the SPA for everything else. `routes_test.go` pins this.
- Layout (clean architecture, as in the other TMD services): `internal/domain` holds the entities and rules without I/O (the rows, tagged `db:"column"`, relations loaded by explicit queries are `db:"-"`; units, attributes, notifications, CSV, settings, tracking keys and the OsmAnd report parser in `osmand.go`). `internal/usecase` holds the use cases, one package each (`units`, `settings`, `audit`, `events`, the in-process broker, `tracking`, the tracking apps' keys and reports), with the store interfaces they need. `internal/infrastructure` holds the adapters: `postgres`, `oidc`, `accounts`, `remotesync`. `internal/delivery/http` is the HTTP adapter. Use cases import only `domain` (and `units` the `events` broker); `delivery` may import `infrastructure` where there is no use case (accounts, OIDC, sync remotes). `postgres/ports.go` checks that the stores implement the use-case interfaces.
- `internal/infrastructure/postgres`: pgx (`pgxpool`) on PostgreSQL, the query helpers (`All`, `One`, `Column`, `Exists`, `Where`, `JSONOrNull`), the stores, and the goose migrations in `migrations/`, which `Migrate` applies on start. `00001_baseline.sql` is the schema the last GORM release left, idempotent so it adopts such a database; change the schema only with a new numbered migration, never by editing an applied one. `TestMigrateAdoptsGormSchema` checks the baseline against `testdata/schema_gorm.sql`. `postgres/postgrestest` gives other packages' database tests a migrated pool and fixtures.
- Sign-in is OIDC only: the web UI signs in at the provider itself (oidc-client-ts, `frontend/src/api/oidc.ts`, reading `GET /ui-config`) and sends its access tokens. `internal/infrastructure/accounts`: the accounts behind those tokens (provisioning, group sync, `ADMIN_GROUP`, back-channel logout revocations), API keys, and the accounts behind tmd-kit `tokens`' API tokens (`tmd_units_api_…`: a user's by OIDC subject, a service account's `service:<name>`, provisioned on first use; `ReplaceServiceToken` for discovery; `RevokeOwner` for userbus and deleted accounts). tmd-kit's `apitoken` stores the tokens and `tokenhttp` serves their routes (`delivery/http/tokens.go`, which also audits them); there is no MCP endpoint, so no MCP tokens. `cmd/units/users.go` subscribes to userbus (`tmd.users.units`) to revoke the tokens of disabled or deleted users and shut out their client certificates (`users.disabled_at`). `internal/infrastructure/oidc`: the access-token verifier (tmd-kit `oidcauth`) with its cache; `oidctest` fakes a provider. `postgres/provider_logouts.go` stores the back-channel logouts for tmd-kit `logout`. `internal/delivery/http/auth`: the bearer middleware (`RequireAuth` takes any `Authenticate`, and puts tmd-kit's `auth.Principal` in the context for `tokenhttp`; read-only tokens may only GET and HEAD), `RequireAdmin` (which also refuses read-only tokens) and the user in the request context.
- Client certificates (`auth/certificate.go`): a request without a token that a proxy in `TRUSTED_PROXIES` names in `PROXY_AUTH_HEADER` by a certificate's common name (tmd-kit `proxyauth` decides when it counts, the same in every service) acts as the account it names (`accounts.UserForCertificate`: the username, or `users.email` from access tokens), without a tmd-kit principal, so the token routes refuse it. Only the direct peer is trusted, so `auth.KeepPeer` wraps `realIP`. Of the WebSocket handshakes only the event streams take one (`RequireWebSocketAuth`, `RequireNotificationAuth`), as `serveEvents` then checks the Origin (own origin only); `auth.Recheck` ends open streams. The UI signs in with it when there is no OIDC session (`frontend/src/auth/session.ts`), asking `GET /api/auth/me`, whose 401 text for an unknown name it reads.
- Notifications (`domain/notification.go`, table `unit_notifications`): alarms, mission updates and mission aborts sent to a unit. A new kind needs its rules in `NotificationKind.rules`; one a unit gets several times per reference ID (`isRepeatable`) also needs the unique indexes changed.
- Notification receivers (`delivery/http/notification_receivers.go`): service accounts with `users.notifications_only`, for third-party systems. `RequireAuth` refuses them everywhere; only `RequireNotificationAuth`, on `GET /api/notifications/events`, lets them in, so a new route is closed to them by default. Their tokens must be revoked before the account is deleted: a service account is recreated, with full access, by the next use of one of its tokens. `serveEvents` (`unit_events.go`) is the WebSocket both event streams share.
- Tracking apps: `GET`/`POST /api/osmand` (`delivery/http/osmand.go`) is public and authenticated by a unit's tracking key (`tmd_units_osmand_…`, stored only as its SHA-256 in `tracking_keys`), never by a bearer token. Keep the key out of logs (the request log logs that path's path only), and keep HEAD unregistered there so it can't store a report. It limits unknown keys per client address and reports per key in memory (`ratelimit.go`). A report acts as the key's creator; `units.ReportPosition` puts a position older than the unit's into the history only, and replaces the unit's `osmand.` attributes.
- `internal/infrastructure/remotesync` holds the sync remotes, tmd-kit `serverid` and `serverkey` the instance's persistent identity in `KEYS_DIR`.
- Read-only caches (`INSTANCE_ROLE`, tmd-kit `instance`; `docs/operations/caches.md`): `cmd/units/replica.go` opens the node and, at a cache, tells the memory and the clients what arrived (`units.Replicated`); `background.go` decides what runs in which role. `postgres.ReplicaTables` lists every table as replicated or local: a new one must join it, and one with secrets is local. At a cache nothing may write a replicated table, not even a sign-in (`accounts.SetReadOnly`, `audit.NewReadOnlyService`); `instance.RefuseWrites` refuses the requests.
- `api/openapi.yaml`: the API description. Update it with every API change.
- `frontend/`: Vite + React 19 + MUI + TanStack Query + react-router 8 + MapLibre, English only (no i18n library), icons from material-symbols through `SymbolIcon` (`src/components/symbols/iconNames.ts` lists them), tests with vitest. Its conventions are in `frontend/README.md`. `go build` embeds `frontend/dist`, so build the UI first.
- Configuration: a new environment variable is a tagged field of `config.Config`; document it in `.env.example` and the table in `docs/configuration/environment.md` (one row each, with the tag's default or `required`). `internal/config/example_test.go` fails when they drift.
- Docs: a docsify site in `docs/`, published with GitHub Pages from `main` (`docs/index.html`, navigation in `docs/_sidebar.md`, which every new page joins). The README stays minimal (summary, link to the docs, quick start, license). The sections: `external/` (dependencies, the reverse proxy), `configuration/` (environment variables, authentication, service discovery), `runtime/` (settings, sync, the audit log), `user/` (the UI, units, notifications, tracking apps, the routes), `operations/` (Docker, upgrading) and `development/`. Links are relative to the page; files outside `docs/` are linked by their GitHub URL. A change an operator has to act on (a renamed variable, a removed route, new tokens) goes into `docs/operations/upgrading.md`, newest release first.

## Commands

```sh
cp .env.example .env                          # local settings, read by go run (DATABASE_URL is required)
docker compose up -d postgres                 # local database (the DATABASE_URL in .env.example)
npm --prefix frontend ci && npm --prefix frontend run build
go run ./cmd/units                            # :8080; needs OIDC_ISSUER and OIDC_CLIENT_ID in .env
npm --prefix frontend run dev                 # UI with hot reload on :5173, proxies /api and /ui-config to :8080

make help                                     # list the targets
make test                                     # go test -race -shuffle=on ./...
make lint                                     # golangci-lint (.golangci.yaml, the shared TMD config) + oxlint
make vuln                                     # govulncheck
make check                                    # lint, vuln and test: what CI runs
./actions.sh                                  # CI's jobs locally, with a throwaway PostgreSQL; never releases (-l lists them)
make fmt                                      # golangci-lint fmt + prettier
go mod tidy -diff                             # CI fails if go.mod isn't tidy
```

- Database tests skip unless `TEST_DATABASE_URL` points at a throwaway PostgreSQL; CI runs them against a PostgreSQL service. They run in parallel and keep apart by random names, so a test that touches every row (such as the history pruning) must stay sequential. The migration tests each migrate a schema of their own. The broker test needs `TEST_AMQP_URL`.
- The lint config is strict (`wsl_v5`, `godot`, `funlen`, `gocyclo` 13, `paralleltest`, `gosec`, `goconst`, ...). Split a function that grows too complex rather than suppressing the finding; any `//nolint` names the linter and gives a reason. Literals several tests share go into the package's `consts_test.go`.
- `make hooks` enables the pre-commit hook in `.githooks/` (hygiene, secrets, `go mod tidy -diff`, format, lint, short tests; oxlint and Prettier when `frontend/` changed).
- Database diagram: `docs/development/database.dbml` ([DBML](https://dbml.dbdiagram.io/docs/)). Always keep it in sync with the schema: every migration in `internal/infrastructure/postgres/migrations/` that adds, changes or drops a table, column, default, index, check or foreign key updates it in the same commit, and so does a tmd-kit update that changes the token tables (`tokens`). A new table also gets a note and joins a `TableGroup`.
