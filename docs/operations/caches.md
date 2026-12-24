# Read-only caches

A cache is a second instance of the whole stack, for example in a vehicle, that holds a read-only copy of the data and stays usable without a connection. How to set one up, and how it is registered, is in the [API's docs](https://github.com/Nils-witt/TMD-API/blob/main/docs/operations/caches.md); the mechanism is [tmd-kit's](https://github.com/Nils-witt/TMD-Kit/blob/main/docs/user/replica.md). This page is about the units server.

It shares the identity of its stack's API: mount the API's `KEYS_DIR` read-only at `INSTANCE_KEYS_DIR` and set `INSTANCE_API_URL`. The API has to start first.

## At the cloud

With `INSTANCE_ROLE=cloud` the server records every change and serves it below `/api/replica/` to the caches registered at the API. The database grows by up to two snapshots and 30 days of changes; with many units that report positions often, the positions are most of it. Remove `INSTANCE_ROLE` to stop: the next start empties the log.

## At a cache

Set `INSTANCE_ROLE=cache`, `CLOUD_URL`, `CLOUD_SERVER_ID` and `CLOUD_PUBLIC_KEY_FILE`, and once, as a superuser, let the database role apply changes without triggers: `GRANT SET ON PARAMETER session_replication_role TO app;`

It follows the cloud's units server, and other caches at their `units_url` while the cloud cannot be reached. A cache

- refuses every change with 403 and the problem type `urn:universam:problem:read-only-instance`, and has no `/api/osmand`: **positions and status reported while it is offline are not recorded**. The web UI still shows its buttons;
- sends changes on `/api/units/events` as they arrive. After a longer absence it leaves out notifications older than five minutes. The same goes for `/api/notifications/events`;
- does not sync from [other servers](../runtime/sync.md) and cleans nothing up: it gets the results from the cloud;
- issues service tokens to its own stack's API over service discovery, but accepts none of the cloud's tokens or API keys. Access tokens of the OpenID provider work as long as they last; offline passes are for the TMD web app, which gets the units from the API;
- writes nothing to the audit log, which is the cloud's.

Update the cloud first, then the caches: they exchange data only at the same database schema.

## What leaves the cloud

Every table except `api_keys`, `tracking_keys`, `api_tokens`, `mcp_tokens` and `mcp_token_scopes`. The audit log is replicated without the entries about tokens, API keys and tracking keys. The list is `ReplicaTables` in `internal/infrastructure/postgres/replica.go`; the server refuses to start with a table that is not in it.

## Monitoring

`replica` in `GET /api/status` holds `epoch`, `position` and `synced_at`. A cache is up to date when its `position` equals the cloud's in the same epoch; `synced_at` is when it last was.
