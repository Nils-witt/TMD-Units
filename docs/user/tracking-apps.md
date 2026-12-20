# Tracking apps

A phone or tracker can report a unit's position with the **OsmAnd protocol**, which [Traccar Client](https://www.traccar.org/client/), OsmAnd's live monitoring and many GPS trackers speak ([the protocol](https://www.traccar.org/osmand/)).

## Setting up an app

1. On the Units page, open **Tracking** on the unit's row and create a key. Give it a label, e.g. the phone it goes on.
2. In the app, enter the **server URL** the dialog shows (`https://<host>/api/osmand`) and the key as the **device identifier**. The key (`tmd_units_osmand_…`) is shown only once; create another if it is lost.
3. Set the app to send in the foreground and the background, as often as the unit needs.

A unit can have several keys, one per device. Deleting a key stops its app at once. Units mirrored from another instance get no keys: their positions come from that instance. Keys are deleted with their unit.

## What a report does

The app sends `GET` or `POST /api/osmand` with the key in `id` (or `deviceid`), the coordinates in `lat` and `lon` (or `location=lat,lon`), and optionally `timestamp`, `speed` (knots), `bearing`, `altitude`, `accuracy` and `valid`. The full list is in the API description (`api/openapi.yaml`, tag `tracking`).

- **A new position** updates the unit, acting as the user who created the key ("deleted user" once that user is gone), goes into its history and is pushed to the UI live.
- **An older position** than the unit's current one, as an app sends when it catches up after being offline, goes into the history only, once per timestamp; the unit stays as it is.
- **`valid=false`** (no GPS fix): the position is ignored, the other values are still stored.
- **Every other parameter** becomes a unit attribute named `osmand.` plus the parameter: `osmand.batt` (battery, %), `osmand.charge` (charging), `osmand.hdop`, `osmand.cell`, `osmand.wifi`, `osmand.driverUniqueId`, and any the app adds. Numbers become number attributes, `true` and `false` booleans, the rest text. Each report replaces all of the unit's `osmand.` attributes, so edit them by hand only knowing that the next report overwrites them. A unit keeps at most 50 attributes; reported ones beyond that are dropped.

A timestamp more than 10 minutes in the future is refused, as are coordinates out of range. Reports leave no entry in the audit log (the position history covers them); creating and deleting keys do (`tracking_key.create`, `tracking_key.delete`).

## Answers and limits

The app only looks at the status: 200 (stored, empty body), 400 (can't be read), 404 (unknown key), 409 (mirrored unit), 429 (too many). Each key may report about twice a second, with bursts of 60. A client address that tries 10 unknown keys then waits 6 seconds per further try, so keys can't be guessed; behind a reverse proxy this needs `TRUSTED_PROXIES` ([Reverse proxy](../external/reverse-proxy.md#tracking-apps)).

The key travels in the query string: it is as secret as a password. The server never logs the query, but the reverse proxy's access log should not either.
