# Development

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

## Pre-commit hook

`make hooks` points git at the versioned hooks in [`.githooks/`](https://github.com/Nils-witt/TMD-Units/blob/main/.githooks/pre-commit). On every commit the hook checks the staged files:

| Check | What it does |
|---|---|
| Hygiene | trailing whitespace and conflict markers, missing final newline, files over 1 MiB, YAML syntax (`tools/yamlcheck`) |
| Secrets | rejects `.env*` (except `.env.example`) and key files. Uses [gitleaks](https://github.com/gitleaks/gitleaks) if installed, otherwise built-in patterns |
| Go (only when Go files changed) | `go mod tidy -diff`, `golangci-lint fmt --diff`, `golangci-lint run`, `go test -short ./...` |
| UI (only when `frontend/` changed) | oxlint, Prettier on the staged UI files, `tsc -b` and vitest |

Run the checks without committing via `./.githooks/pre-commit`, and skip them once with `git commit --no-verify`.

## Database diagram

[`docs/development/database.dbml`](https://github.com/Nils-witt/TMD-Units/blob/main/docs/development/database.dbml) describes the tables and their relationships in [DBML](https://dbml.dbdiagram.io/docs/). Paste it into [dbdiagram.io](https://dbdiagram.io/d) to see the diagram. It shows the schema after the last migration; a new migration changes it in the same commit.

## CI

`.github/workflows/ci.yaml` runs on pushes to `main` and on pull requests: `go mod verify`, a `go mod tidy` check, the build, `go test -race -shuffle=on` with the database tests against a PostgreSQL service, golangci-lint, govulncheck, the UI's format check, lint, tests and build, and a check that the shared section of `CLAUDE.md` matches the TMD root's copy (read with the Actions secret `TMD_ROOT_TOKEN`; Dependabot runs skip it). CodeQL scans the Go and TypeScript code. The Docker workflow builds the image on pull requests too and scans it with Trivy; fixable HIGH and CRITICAL findings fail it. Dependabot (`.github/dependabot.yaml`) opens daily updates for Go modules, npm packages, GitHub Actions and the Docker base images.

The UI's conventions are in [`frontend/README.md`](https://github.com/Nils-witt/TMD-Units/blob/main/frontend/README.md), the code's in [`CLAUDE.md`](https://github.com/Nils-witt/TMD-Units/blob/main/CLAUDE.md).
