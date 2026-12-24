# Audit log

Administrators can see who created, changed or deleted which users (notification receivers included), API tokens, API keys, sync remotes, units and tracking app keys, on the Audit log page or at `GET /api/audit-log`. A unit's position is never recorded, including removing it, since the position history already covers it; an update that changes only the position leaves no entry. Entries are kept forever unless `AUDIT_LOG_RETENTION` is set to a duration (e.g. `2160h` for 90 days); older entries are then deleted hourly.
