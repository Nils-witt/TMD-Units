# Dependencies

| Dependency | Required | Used for |
|---|---|---|
| PostgreSQL | yes | Units, positions, notifications, users, tokens, sync remotes, audit log |
| Disk (`KEYS_DIR`) | yes | The instance's sync identity (server UUID and RSA key pair) |
| OpenID Connect provider (Keycloak, Authentik, ...) | yes | Sign-in, group sync, back-channel logout |
| RabbitMQ | no | Service discovery for the TMD services, sharing back-channel logouts |
| Other TMD units server instances | no | Sync remotes |

Clients in the TMD stack: the [TMD-API](https://github.com/Nils-witt/TMD-API) reads the units with a service token, and other web apps (e.g. MapExplorer) can call the API from the browser.

The packages every TMD service shares come from [tmd-kit](https://github.com/Nils-witt/TMD-Kit) (`nilswitt.dev/tmd-kit`): build info, logging, the health endpoints, OIDC token verification, back-channel logouts, static API tokens, user events and service discovery.

## PostgreSQL

On startup the server migrates the database: the versioned migrations in `internal/infrastructure/postgres/migrations` run with [goose](https://github.com/pressly/goose), and instances starting together wait for the one migrating. A database the GORM releases created is adopted as it is, if the last GORM release has run on it; see [Upgrading](../operations/upgrading.md).

## OpenID Connect provider

How to register the client, and how accounts, groups and tokens work, is in [Authentication](../configuration/authentication.md).

## RabbitMQ

With `AMQP_URL` set, the server shares back-channel logouts on the fanout exchange `AMQP_LOGOUT_EXCHANGE` (`oidc.logout`, queue `oidc.logout.units`), revokes the tokens and refuses the client certificates of users the API's directory sync disables (fanout exchange `tmd.users`, queue `tmd.users.units`), and, with `SERVICE_DISCOVERY_SECRET`, takes part in [service discovery](../configuration/service-discovery.md).
