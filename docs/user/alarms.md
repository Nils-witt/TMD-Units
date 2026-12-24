# Alarms

Other systems, such as a dispatch system, alarm a unit with `POST /api/units/{id}/alarms`, authenticated like any API client (an API token, for instance a service account's, or an OIDC access token). An alarm needs coordinates (`lat`, `lon`) and a `title`; an `address`, free-text `details` (line breaks allowed), a `referenceId` (the sender's own ID, e.g. the incident number) and the `timestamp` it was raised (default: now) are optional. Alarms are kept as a history per unit and need no acknowledgement. The `referenceId` is unique per unit: sending an alarm with it again updates that alarm instead of adding another, so senders can resend and correct alarms safely.

Each alarm is pushed on the unit event stream as `{type: "alarm", id: <unit id>, alarm}`; the UI then shows it in a notification, under **Alarms** on the Units page, and as an orange pin while the unit's track is shown on the map. Alarms are deleted with their unit, and are not synced: an alarm sent to a mirrored unit stays on the instance that received it. Receiving and updating alarms is recorded in the audit log (`unit.alarm_create`, `unit.alarm_update`), without the coordinates.

## Receiving alarms in other systems

A third-party system, such as a pager gateway or a station display, receives every alarm as it arrives over a WebSocket. It gets a service account of its own that can do nothing else: no unit, position or other route is open to it.

1. On the **Users** page, choose **New service account**, enter a name and tick **Only receive alarms**. The account shows up as an **Alarm receiver** (`POST /api/alarm-receivers` does the same).
2. Create an API token for it in the dialog that follows. That needs membership of `ADMIN_GROUP`. The token is shown once; hand it to the system's operator. Several tokens can be valid at once, so one can be replaced without an interruption.
3. The system connects to `wss://<host>/api/alarms/events` with the header `Authorization: Bearer <token>`:

```sh
websocat -H "Authorization: Bearer $TOKEN" wss://units.example.com/api/alarms/events
```

Each alarm is one JSON text message:

```json
{
  "type": "alarm",
  "unit": { "id": "0193…", "name": "Florian 1-44-1" },
  "alarm": {
    "id": "0193…", "lat": 50.1, "lon": 7.2, "title": "Brand 3", "address": "Hauptstr. 1", "details": null,
    "referenceId": "E-2026-17", "timestamp": "2026-01-02T03:04:05Z",
    "createdAt": "2026-01-02T03:04:06.123456Z", "updatedAt": "2026-01-02T03:04:06.123456Z"
  }
}
```

An incident that alarms three units arrives as three messages, usually with the same `referenceId`. An updated alarm is sent again with the same `id` and a newer `updatedAt`.

**Reconnecting:** the system should reconnect whenever the connection ends, with a growing delay, and pass the newest `updatedAt` it has seen: `/api/alarms/events?since=2026-01-02T03:04:06.123456Z`. The server first sends the alarms it missed, at most those of the last 24 hours. Some can arrive twice, so ignore an alarm whose `id` and `updatedAt` were handled already. The server doesn't track whether a system received an alarm.

**Detaching a system:** revoke its token (**API tokens**) or delete the account; an open connection ends within a minute. An existing service account can't be turned into an alarm receiver: create a new one. Alarm receivers connect to the cloud, not to a [read-only cache](../operations/caches.md), which doesn't accept their tokens.
