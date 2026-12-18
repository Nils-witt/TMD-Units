# TMD-Units (tmd-units)

The TMD units server (module `nilswitt.dev/tmd-units`, binary `units`): a Go web server with PostgreSQL where everyone signs in at an OpenID Connect provider, with a React UI embedded into the binary. In the TMD stack it is the units server of Universam: the [TMD-API](https://github.com/Nils-witt/TMD-API) follows its units' FMS statuses and positions, and dispatch systems alarm units through it.

**Documentation: https://nils-witt.github.io/TMD-Units/** (sources in [`docs/`](docs/README.md)): dependencies and the reverse proxy, environment variables, authentication, runtime settings, the user guide and API, operations and development.

To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Quick start

```sh
cp .env.example .env                                # local settings; go run reads .env
docker compose up -d postgres                       # start Postgres (the DATABASE_URL in .env.example)
npm --prefix frontend ci && npm --prefix frontend run build   # build the UI that go:embed picks up
go run ./cmd/units                                  # run on :8080 (set OIDC_ISSUER and OIDC_CLIENT_ID in .env)
```

The server needs an OpenID Connect provider: it refuses to start without `OIDC_ISSUER` and `OIDC_CLIENT_ID`, and it reaches the provider at startup. Set `ADMIN_GROUP` to a group whose members become administrators with their next request; how to register the client and how accounts, groups and tokens work is in [Authentication](https://nils-witt.github.io/TMD-Units/#/configuration/authentication).

On startup the server also migrates the database: the versioned migrations in `internal/infrastructure/postgres/migrations` run with [goose](https://github.com/pressly/goose), and instances starting together wait for the one migrating. A database the GORM releases created is adopted as it is, if the last GORM release has run on it; see [Upgrading](https://nils-witt.github.io/TMD-Units/#/operations/upgrading).

## License

Copyright (C) 2026 Nils Witt

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, version 3 of the License.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for more details.

You should have received a copy of the GNU General Public License along with this program. If not, see <https://www.gnu.org/licenses/>. The full text is in [LICENSE](LICENSE) and [COPYING](COPYING).
