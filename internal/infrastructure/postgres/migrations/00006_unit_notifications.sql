-- +goose Up
-- Units get more than alarms: a notification has a kind, and each kind its
-- own required fields (internal/domain/notification.go).
ALTER TABLE unit_alarms RENAME TO unit_notifications;
ALTER TABLE unit_notifications RENAME CONSTRAINT unit_alarms_pkey TO unit_notifications_pkey;
ALTER TABLE unit_notifications RENAME CONSTRAINT fk_unit_alarms_unit TO fk_unit_notifications_unit;
ALTER TABLE unit_notifications RENAME CONSTRAINT fk_unit_alarms_created_by TO fk_unit_notifications_created_by;
ALTER TABLE unit_notifications RENAME CONSTRAINT fk_unit_alarms_updated_by TO fk_unit_notifications_updated_by;
ALTER INDEX idx_unit_alarms_unit_timestamp RENAME TO idx_unit_notifications_unit_timestamp;

-- What is stored so far are alarms. The default only fills those: a new row
-- has to name its kind.
ALTER TABLE unit_notifications ADD COLUMN kind text NOT NULL DEFAULT 'alarm';
ALTER TABLE unit_notifications ALTER COLUMN kind DROP DEFAULT;
ALTER TABLE unit_notifications ADD COLUMN changed text[] NOT NULL DEFAULT '{}';
ALTER TABLE unit_notifications
    ALTER COLUMN title DROP NOT NULL,
    ALTER COLUMN latitude DROP NOT NULL,
    ALTER COLUMN longitude DROP NOT NULL,
    ADD CONSTRAINT chk_unit_notifications_position CHECK ((latitude IS NULL) = (longitude IS NULL)),
    ADD CONSTRAINT chk_unit_notifications_alarm CHECK (kind <> 'alarm' OR (title IS NOT NULL AND latitude IS NOT NULL)),
    ADD CONSTRAINT chk_unit_notifications_mission CHECK (kind NOT IN ('mission_update', 'mission_abort') OR reference_id IS NOT NULL);

-- A resent notification replaces the one it repeats. A mission is updated
-- more than once, so there the timestamp tells the updates apart.
DROP INDEX idx_unit_alarms_unit_reference;
CREATE UNIQUE INDEX idx_unit_notifications_reference ON unit_notifications (unit_id, kind, reference_id)
    WHERE reference_id IS NOT NULL AND kind <> 'mission_update';
CREATE UNIQUE INDEX idx_unit_notifications_update ON unit_notifications (unit_id, reference_id, "timestamp")
    WHERE kind = 'mission_update';

ALTER TABLE users RENAME COLUMN alarms_only TO notifications_only;

-- +goose Down
ALTER TABLE users RENAME COLUMN notifications_only TO alarms_only;

-- The older release knows nothing but alarms, and would show the others as such.
DELETE FROM unit_notifications WHERE kind <> 'alarm';
DROP INDEX idx_unit_notifications_update;
DROP INDEX idx_unit_notifications_reference;
ALTER TABLE unit_notifications
    DROP CONSTRAINT chk_unit_notifications_mission,
    DROP CONSTRAINT chk_unit_notifications_alarm,
    DROP CONSTRAINT chk_unit_notifications_position,
    ALTER COLUMN title SET NOT NULL,
    ALTER COLUMN latitude SET NOT NULL,
    ALTER COLUMN longitude SET NOT NULL,
    DROP COLUMN changed,
    DROP COLUMN kind;

ALTER INDEX idx_unit_notifications_unit_timestamp RENAME TO idx_unit_alarms_unit_timestamp;
ALTER TABLE unit_notifications RENAME CONSTRAINT fk_unit_notifications_updated_by TO fk_unit_alarms_updated_by;
ALTER TABLE unit_notifications RENAME CONSTRAINT fk_unit_notifications_created_by TO fk_unit_alarms_created_by;
ALTER TABLE unit_notifications RENAME CONSTRAINT fk_unit_notifications_unit TO fk_unit_alarms_unit;
ALTER TABLE unit_notifications RENAME CONSTRAINT unit_notifications_pkey TO unit_alarms_pkey;
ALTER TABLE unit_notifications RENAME TO unit_alarms;
CREATE UNIQUE INDEX idx_unit_alarms_unit_reference ON unit_alarms (unit_id, reference_id) WHERE reference_id IS NOT NULL;
