# Units

A unit has a name, a tactical name and a tactical symbol, attributes, a live **position** (with accuracy, height, speed and course, and a position history) and an **FMS status** (0-9).

## FMS status

Setting a status (`PUT /api/units/{id}/status`) changes it; the same status again changes nothing. FMS 0, 5 and 9 are **status requests**: the status stays, and the request waits, pending, until it is acknowledged (`POST /api/units/{id}/status-requests/{code}/acknowledge`). A synced unit's request is acknowledged at its remote.

## Positions

`PUT /api/units/{id}/position` sets the position. A position set in the UI (on the map, or a new one in a unit's dialog) has an accuracy of 0 m, as it is placed by hand; the history is at `GET /api/units/{id}/positions`, and where every unit was at a given time at `GET /api/units/positions?at=`. It is kept forever unless `POSITION_HISTORY_RETENTION` is set; each unit's newest position always stays.

Tracking apps on phones or trackers can report the position themselves; see [Tracking apps](tracking-apps.md).

## CSV import and export

`GET /api/units/csv` exports the local units; `POST /api/units/csv` imports units from CSV (up to 4 MiB). Both are on the Units page.

## Notifications

Other systems alarm units and tell them about changed and aborted missions; see [Notifications](notifications.md). Units mirrored from another instance can only be changed there ([Sync between instances](../runtime/sync.md)).
