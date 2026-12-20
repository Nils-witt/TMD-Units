-- +goose Up
-- Tracking keys let apps that speak the OsmAnd protocol (GET or POST
-- /api/osmand) report a unit's position. Only the key's SHA-256 is stored:
-- the key itself is shown once, when it is created. A report acts as the
-- key's creator; when that user is deleted, the key keeps working and the
-- positions it records have no recorder.
CREATE TABLE tracking_keys (
    id uuid PRIMARY KEY,
    unit_id uuid NOT NULL,
    key_hash bytea NOT NULL,
    label text NOT NULL DEFAULT '',
    created_at timestamp with time zone NOT NULL,
    last_used_at timestamp with time zone,
    created_by_id bigint,
    CONSTRAINT fk_tracking_keys_unit FOREIGN KEY (unit_id) REFERENCES units (id) ON DELETE CASCADE,
    CONSTRAINT fk_tracking_keys_created_by FOREIGN KEY (created_by_id) REFERENCES users (id) ON DELETE SET NULL
);
CREATE UNIQUE INDEX idx_tracking_keys_key_hash ON tracking_keys (key_hash);
CREATE INDEX idx_tracking_keys_unit_id ON tracking_keys (unit_id);

-- +goose Down
DROP TABLE tracking_keys;
