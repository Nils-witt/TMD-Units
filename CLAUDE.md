# TMD-Units (go-unit-mangement)

The units server of Universam: units with FMS status, status requests, positions with history, alarms, users and groups, SSO, and sync between instances. A React UI is embedded in the binary.

<!-- BEGIN TMD SHARED: identical in every TMD repository's CLAUDE.md; change it in all of them at once. -->

## TMD: shared instructions

This section is the same in the CLAUDE.md of every TMD repository: the TMD root (the deployment), `api/`, `frontend/`, `Tiles/`, `address-serv/`, `address-collectors/` and `unitsServe/`. The project's own notes follow it.

### Required skills

- **Go** (any Go coding, review, debugging, troubleshooting or setup task): load `golang-how-to` first, which picks the other Go skills a task needs. Also load these at the start of every Go task, whether or not the task mentions them:
  `golang-code-style`, `golang-naming`, `golang-documentation`, `golang-error-handling`, `golang-safety`, `golang-security`, `golang-testing`, `golang-modernize`, `golang-design-patterns`, `golang-data-structures`, `golang-database`, `golang-troubleshooting`, `golang-continuous-integration`.
  They come from `samber/cc-skills-golang` (`<repo>:<skill>` where a repo vendors them in `.claude/skills/`, pinned by `skills-lock.json`).
- **React / TypeScript** (the SPA in `frontend/`, and the UIs embedded in the tile server, address-serv and the units server under their `frontend/`): load `vercel-react-best-practices` for any React code, and `web-design-guidelines` when building or reviewing UI.
- **Security** (a security review or audit, or a change to auth, tokens, sessions, CORS or proxy trust): load `security-audit`, in addition to `golang-security` for Go.

### The stack

| Directory             | Repository         | What                                                                             |
| --------------------- | ------------------ | -------------------------------------------------------------------------------- |
| `./` (TMD)            | TMD                | Deployment: `compose.yaml`, `.env.example`, `docs/REVERSE-PROXY.md`, `Backup.md` |
| `api/`                | TMD-API            | Universam's API (Go, clean architecture, PostgreSQL)                             |
| `frontend/`           | TMD-SPA            | Universam's SPA (Vite, React 19, TypeScript)                                     |
| `Tiles/`              | TMD-Tiles          | tileserve-go: map tiles, geo objects, layers (Go + embedded React UI)            |
| `address-serv/`       | TMD-Address        | Addresses, geo objects, suggestions, collectors (Go + embedded React UI)         |
| `address-collectors/` | address-collectors | Collector executables for address-serv (Go standard library only)                |
| `unitsServe/`         | TMD-Units          | go-unit-mangement: units, FMS status, positions (Go + embedded React UI)         |

Each directory is its own Git repository with its own `main`. The TMD root does not track the others (they show as untracked there), so commit in the repository you changed. How the services depend on each other is in the TMD root's `README.md`.

### Working rules

- Commit messages carry no `Co-Authored-By` or other Claude/AI attribution trailers.
- Keep the docs true in the same change: this repository's `CLAUDE.md` (and any nested `CLAUDE.md`), `README.md`, `docs/` and the API spec it serves. A new or renamed environment variable, port or service URL also goes into the TMD root's `compose.yaml`, `.env.example` and `README.md`. A changed public path or header also goes into this repository's and the TMD root's `docs/REVERSE-PROXY.md`.
- Contracts between repositories: when you change one side, check the other.
  - Service discovery (`servicebus`, RabbitMQ topic exchange `tmd.services`) has its own copy in the API, the tile server, address-serv and the units server. OIDC back-channel logouts (`logoutbus`, fanout exchange `oidc.logout`) have one in the API, the tile server and address-serv. The copies differ in their connection code, but their wire formats must stay compatible.
  - The SPA calls the API, address-serv (`/api/suggest/*`) and the tile server directly.
  - Collectors implement address-serv's `docs/collectors/contract.md`.
- Comments explain why. Don't restate names.
- Before reporting work as done, run the repository's lint and tests (commands below). Tests that need PostgreSQL, Redis or RabbitMQ are skipped without their environment variable (in the API, without Docker, which they start containers in). Say so when they did not run.

<!-- END TMD SHARED -->

## This repository

- `main.go` reads the configuration (`internal/config`, environment variables only), opens the database, runs the sync manager and starts `internal/server`. `discovery.go` wires service discovery (`internal/servicebus`).
- `internal/server`: HTTP handlers on the standard library `ServeMux` (method patterns such as `GET /api/units`), one file per resource, plus CORS, rate limiting, trusted proxies and the SPA fallback.
- `internal/database` and `internal/models`: GORM on PostgreSQL. `internal/units` is the unit domain, `internal/auth` password, session, API key and OIDC auth, `internal/remotesync` the sync remotes, `internal/serverid` and `internal/serverkey` the instance's persistent identity in `KEYS_DIR`, `internal/audit` the audit log, `internal/settings` the instance settings.
- `api/openapi.yaml`: the API description. Update it with every API change.
- `frontend/`: Vite + React + MUI + TanStack Query + i18next + MapLibre. `go build` embeds `frontend/dist`, so build the UI first.
- Configuration: document each new environment variable in `.env.example` and the Configuration table in `README.md`.

## Commands

```sh
docker compose up -d postgres                 # local database (the DATABASE_URL default)
npm --prefix frontend ci && npm --prefix frontend run build
ADMIN_PASSWORD=change-me go run .             # :8080
npm --prefix frontend run dev                 # UI with hot reload on :5173, proxies /api to :8080

go vet ./... && go test -race ./...
golangci-lint run ./... && govulncheck ./...
go mod tidy -diff                             # CI fails if go.mod isn't tidy
npm --prefix frontend run lint && npm --prefix frontend run format:check
```

- Database tests skip unless `TEST_DATABASE_URL` points at a throwaway PostgreSQL. The broker test needs `TEST_AMQP_URL`.
- `npm install` in `frontend/` sets up the Husky pre-commit hook (oxlint, golangci-lint, govulncheck).
