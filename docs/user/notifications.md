# Notifications

Other systems, such as a dispatch system, tell a unit about its missions with `POST /api/units/{id}/notifications`, authenticated like any API client (an API token, for instance a service account's, or an OIDC access token). The `kind` says what about:

| Kind | Meaning | Needs |
|------|---------|-------|
| `alarm` | The unit is sent to a mission | `lat`, `lon`, `title` |
| `mission_update` | The mission changed, for instance its address or type | `referenceId`, `title`, `changed` |
| `mission_abort` | The unit is called off the mission | `referenceId` |

- `title` is the mission's type, `address` its address, and `details` free text (line breaks allowed), for instance why the mission was aborted.
- `referenceId` is the sender's own ID of the mission, e.g. the incident number: the same in every notification about it.
- `changed` lists what an update changed: `type` (the title), `address`, `position` or `details`. An update holds the whole mission as it is now, so whoever missed the earlier notifications still gets it all.
- `timestamp` is when the alarm was raised or the mission changed (default: now).

```json
{
  "kind": "mission_update", "referenceId": "E-2026-17", "changed": ["address", "position"],
  "title": "Brand 3", "address": "Hauptstr. 11", "lat": 50.1, "lon": 7.2, "timestamp": "2026-01-02T03:10:00Z"
}
```

Notifications are kept as a history per unit and need no acknowledgement. **Resending is safe:** an alarm or abort with the `referenceId` of one the unit already has updates that one instead of adding another. Updates of a mission add up; only one with the same `timestamp` replaces an earlier one, so send a `timestamp` with updates you may resend.

Each notification is pushed on the unit event stream as `{type: "notification", id: <unit id>, notification}`. The web UI announces it at the top of the page (alarms in red, updates in blue, aborts in grey; an open alarm gives way only to another alarm or to news of its mission) and lists all of them under **Notifications** on the Units page. While the unit's track is on the map, an orange pin shows where its newest mission is, until that is aborted. Notifications are deleted with their unit, and are not synced: one sent to a mirrored unit stays on the instance that received it. Receiving and updating them is recorded in the audit log (`unit.notification_create`, `unit.notification_update`), without the coordinates.

`GET` and `POST /api/units/{id}/alarms`, from before there were other kinds, still work for alarms but are deprecated.

## Receiving notifications in other systems

A third-party system, such as a pager gateway or a station display, receives every notification as it arrives over a WebSocket. It gets a service account of its own that can do nothing else: no unit, position or other route is open to it.

1. On the **Users** page, choose **New service account**, enter a name and tick **Only receive notifications**. The account shows up as a **Notification receiver** (`POST /api/notification-receivers` does the same).
2. Create an API token for it in the dialog that follows. That needs membership of `ADMIN_GROUP`. The token is shown once; hand it to the system's operator. Several tokens can be valid at once, so one can be replaced without an interruption.
3. The system connects to `wss://<host>/api/notifications/events` with the header `Authorization: Bearer <token>`:

```sh
websocat -H "Authorization: Bearer $TOKEN" wss://units.example.com/api/notifications/events
```

Each notification is one JSON text message:

```json
{
  "type": "notification",
  "unit": { "id": "0193…", "name": "Florian 1-44-1" },
  "notification": {
    "id": "0193…", "kind": "alarm", "lat": 50.1, "lon": 7.2, "title": "Brand 3", "address": "Hauptstr. 1", "details": null,
    "referenceId": "E-2026-17", "changed": [], "timestamp": "2026-01-02T03:04:05Z",
    "createdAt": "2026-01-02T03:04:06.123456Z", "updatedAt": "2026-01-02T03:04:06.123456Z"
  }
}
```

**The system must look at `kind`**, and skip the kinds it doesn't know: an abort is not another alarm. To receive only some, name them in the address: `/api/notifications/events?kinds=alarm,mission_abort`. Everything but `id`, `kind`, `changed` and the times can be null.

A mission that alarms three units arrives as three messages, usually with the same `referenceId`. An updated notification is sent again with the same `id` and a newer `updatedAt`.

**Reconnecting:** the system should reconnect whenever the connection ends, with a growing delay, and pass the newest `updatedAt` it has seen: `/api/notifications/events?since=2026-01-02T03:04:06.123456Z`. The server first sends the notifications it missed, at most those of the last 24 hours. Some can arrive twice, so ignore one whose `id` and `updatedAt` were handled already. The server doesn't track whether a system received a notification.

**Detaching a system:** revoke its token (**API tokens**) or delete the account; an open connection ends within a minute. An existing service account can't be turned into a notification receiver: create a new one. Notification receivers connect to the cloud, not to a [read-only cache](../operations/caches.md), which doesn't accept their tokens.
