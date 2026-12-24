# Web UI

Sign in at the OpenID Connect provider; the server has no passwords of its own. With a client certificate, where the administrator set that up, you are signed in without it.

| Page | Who | What |
|---|---|---|
| **Units** | everyone | The units with their FMS status, position, tactical name and symbol; create, edit, import and export them ([Units](units.md)); keys for tracking apps under **Tracking** ([Tracking apps](tracking-apps.md)) |
| **Map** | everyone | The units on a map, and a unit's track with its current mission; set a unit's position by clicking the map (a unit's menu, or the button in the top left for units without a position), with an accuracy of 0 m |
| **API tokens** (account menu) | everyone | Your API tokens ([Authentication](../configuration/authentication.md#api-tokens)) |
| **Users**, **Groups** | admins | Accounts, the administrator role, service accounts' tokens; the groups synced from the provider |
| **Settings** | admins | The map style ([Settings](../runtime/settings.md)) |
| **Sync** | admins | Sync remotes ([Sync between instances](../runtime/sync.md)) |
| **Audit log** | admins | Who changed what ([Audit log](../runtime/audit-log.md)) |

Unit changes appear live: the UI follows the unit event WebSocket (`/api/units/events`). `INSTANCE_NAME` replaces the product name in the header.
