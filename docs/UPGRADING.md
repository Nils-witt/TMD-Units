# Upgrading

## To the goose migrations release

The server now migrates its database with versioned [goose](https://github.com/pressly/goose) migrations instead of
GORM's AutoMigrate. On start it applies the missing ones, recorded in the table `goose_db_version`; instances
starting together wait for the one migrating.

The first migration is a baseline of the schema the last GORM release left: it adopts such a database without
changing it, and creates the schema in an empty one. It no longer runs the one-time conversions the GORM releases
ran on every start (the first entry of each unit's position history, and moving the statuses 0, 5 and 9 into
status requests). A database that hasn't been started with the last GORM release since those conversions arrived
must first be: start the last GORM build (`main` before this release) once against it, then this one.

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
