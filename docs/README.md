# TMD-Units

The TMD units server (module `nilswitt.dev/tmd-units`, binary `units`): a Go web server with PostgreSQL where everyone signs in at an OpenID Connect provider. The web UI (Vite + React, MapLibre) is built and embedded into the binary.

In the TMD stack it is the units server of Universam: the [TMD-API](https://github.com/Nils-witt/TMD-API) follows its units' FMS statuses and positions, and dispatch systems alarm units through it. To report a vulnerability, see [SECURITY.md](https://github.com/Nils-witt/TMD-Units/blob/main/SECURITY.md).

## Features

- **Units** with a name, tactical name and symbol, live **positions** (with a position history) and an **FMS status** (0-9). FMS 0, 5 and 9 are **status requests** that wait to be acknowledged instead of changing the status.
- **Notifications** about missions, sent to a unit by other systems (e.g. a dispatch system): alarms, updates and aborts, kept as a history and pushed live, also to third-party systems ([Notifications](user/notifications.md)).
- **Live updates** of every unit change over a WebSocket (`/api/units/events`).
- **CSV import and export** of units.
- **Map** of the units (MapLibre; OpenStreetMap or any style an administrator sets).
- **Sync between instances**: mirror the units of other instances, signed with each instance's key pair ([Syncing units](runtime/sync.md)).
- **Users** from an OpenID Connect provider, with group sync and an admin group; API tokens (for users and service accounts) and RS256 API keys for API clients, and the access tokens of other trusted applications ([Authentication](configuration/authentication.md)).
- **Service discovery** over RabbitMQ: hands the TMD API its token automatically ([Service discovery](configuration/service-discovery.md)).
- **Audit log** of changes, with optional retention ([Audit log](runtime/audit-log.md)).
- **Web UI** embedded in the binary, in English.

## How these docs are organized

| Section | What it covers |
|---|---|
| **External components** | PostgreSQL, the OpenID provider, RabbitMQ, the reverse proxy |
| **Configuration** | Environment variables, authentication, service discovery |
| **Runtime configuration** | What admins change while it runs: users, the map style, sync remotes, the audit log |
| **User guide** | The web UI, units and FMS statuses, notifications, the API |
| **Operations** | Docker, upgrading |
| **Development** | Make targets, checks, releasing |
