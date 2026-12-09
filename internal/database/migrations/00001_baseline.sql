-- +goose Up
-- The schema as GORM AutoMigrate and the hand-written SQL of Connect left it
-- in the last release before goose. Every statement is idempotent, so a
-- database that release migrated accepts this migration unchanged, and an
-- empty one gets the same schema. The column types, nullability and index
-- names are GORM's, which is why the timestamps have no defaults: the
-- queries set them.

CREATE TABLE IF NOT EXISTS users (
    id bigserial PRIMARY KEY,
    username text NOT NULL,
    password_hash text NOT NULL,
    is_admin boolean NOT NULL DEFAULT false,
    oidc_issuer text,
    oidc_subject text,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);

CREATE TABLE IF NOT EXISTS sessions (
    id bigserial PRIMARY KEY,
    token_hash text NOT NULL,
    user_id bigint NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    api_token boolean NOT NULL DEFAULT false,
    name text NOT NULL DEFAULT '',
    created_at timestamp with time zone
);

CREATE TABLE IF NOT EXISTS groups (
    id bigserial PRIMARY KEY,
    name text NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);

CREATE TABLE IF NOT EXISTS user_groups (
    user_id bigint NOT NULL,
    group_id bigint NOT NULL,
    PRIMARY KEY (user_id, group_id)
);

CREATE TABLE IF NOT EXISTS sync_remotes (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    base_url text NOT NULL,
    poll_interval_sec bigint NOT NULL,
    enabled boolean NOT NULL,
    last_sync_at timestamp with time zone,
    last_sync_status text NOT NULL DEFAULT '',
    last_sync_error text NOT NULL DEFAULT '',
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);

CREATE TABLE IF NOT EXISTS units (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    latitude double precision,
    longitude double precision,
    height double precision,
    accuracy double precision,
    speed double precision,
    course double precision,
    position_timestamp timestamp with time zone,
    status smallint,
    status_timestamp timestamp with time zone,
    symbol jsonb,
    tactical_name jsonb,
    attributes jsonb,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    created_by_id bigint,
    updated_by_id bigint,
    sync_remote_id uuid
);

CREATE TABLE IF NOT EXISTS unit_groups (
    unit_id uuid NOT NULL,
    group_id bigint NOT NULL,
    PRIMARY KEY (unit_id, group_id)
);

CREATE TABLE IF NOT EXISTS unit_positions (
    id bigserial PRIMARY KEY,
    unit_id uuid NOT NULL,
    latitude double precision NOT NULL,
    longitude double precision NOT NULL,
    height double precision,
    accuracy double precision,
    speed double precision,
    course double precision,
    "timestamp" timestamp with time zone NOT NULL,
    created_at timestamp with time zone,
    recorded_by_id bigint
);

CREATE TABLE IF NOT EXISTS unit_status_requests (
    unit_id uuid NOT NULL,
    code smallint NOT NULL,
    "timestamp" timestamp with time zone NOT NULL,
    acknowledged_at timestamp with time zone,
    acknowledged_by text,
    PRIMARY KEY (unit_id, code)
);

CREATE TABLE IF NOT EXISTS unit_alarms (
    id uuid PRIMARY KEY,
    unit_id uuid NOT NULL,
    latitude double precision NOT NULL,
    longitude double precision NOT NULL,
    title text NOT NULL,
    address text,
    details text,
    reference_id text,
    "timestamp" timestamp with time zone NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    created_by_id bigint,
    updated_by_id bigint
);

CREATE TABLE IF NOT EXISTS audit_logs (
    id bigserial PRIMARY KEY,
    created_at timestamp with time zone,
    actor_id bigint,
    actor_name text NOT NULL DEFAULT '',
    action text NOT NULL,
    target_type text NOT NULL DEFAULT '',
    target_id text NOT NULL DEFAULT '',
    target_name text NOT NULL DEFAULT '',
    details jsonb,
    remote_addr text NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS settings (
    key text PRIMARY KEY,
    value text NOT NULL,
    updated_at timestamp with time zone
);

CREATE TABLE IF NOT EXISTS api_keys (
    id uuid PRIMARY KEY,
    user_id bigint NOT NULL,
    name text NOT NULL,
    public_key_pem text NOT NULL,
    created_at timestamp with time zone,
    last_used_at timestamp with time zone
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username ON users (username);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_oidc_identity ON users (oidc_issuer, oidc_subject);
-- SSO accounts are looked up by subject alone. Not unique: accounts
-- provisioned while lookups were keyed by issuer and subject may share a
-- subject.
CREATE INDEX IF NOT EXISTS idx_users_oidc_subject ON users (oidc_subject) WHERE oidc_subject IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_sessions_token_hash ON sessions (token_hash);
CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions (user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions (expires_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_groups_name ON groups (name);
CREATE INDEX IF NOT EXISTS idx_user_groups_group_id ON user_groups (group_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_units_name ON units (name);
CREATE INDEX IF NOT EXISTS idx_units_sync_remote_id ON units (sync_remote_id);
CREATE INDEX IF NOT EXISTS idx_unit_groups_group_id ON unit_groups (group_id);
CREATE INDEX IF NOT EXISTS idx_unit_positions_unit_timestamp ON unit_positions (unit_id, "timestamp" DESC);
CREATE INDEX IF NOT EXISTS idx_unit_alarms_unit_timestamp ON unit_alarms (unit_id, "timestamp" DESC);
-- An alarm's reference ID identifies it within its unit, so a resent alarm
-- updates the one it refers to.
CREATE UNIQUE INDEX IF NOT EXISTS idx_unit_alarms_unit_reference ON unit_alarms (unit_id, reference_id) WHERE reference_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at ON audit_logs (created_at);
CREATE INDEX IF NOT EXISTS idx_audit_logs_actor_id ON audit_logs (actor_id);
CREATE INDEX IF NOT EXISTS idx_audit_logs_action ON audit_logs (action);
CREATE INDEX IF NOT EXISTS idx_audit_logs_target ON audit_logs (target_type, target_id);
CREATE INDEX IF NOT EXISTS idx_api_keys_user_id ON api_keys (user_id);

-- PostgreSQL has no ADD CONSTRAINT IF NOT EXISTS, so each foreign key is
-- looked up by name first. The names are the ones GORM gave them.
-- +goose StatementBegin
DO $$
DECLARE
    fk record;
BEGIN
    FOR fk IN SELECT * FROM (VALUES
        ('fk_sessions_user', 'sessions', 'FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE'),
        ('fk_user_groups_user', 'user_groups', 'FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE'),
        ('fk_user_groups_group', 'user_groups', 'FOREIGN KEY (group_id) REFERENCES groups (id) ON DELETE CASCADE'),
        ('fk_units_created_by', 'units', 'FOREIGN KEY (created_by_id) REFERENCES users (id) ON DELETE SET NULL'),
        ('fk_units_updated_by', 'units', 'FOREIGN KEY (updated_by_id) REFERENCES users (id) ON DELETE SET NULL'),
        ('fk_units_sync_remote', 'units', 'FOREIGN KEY (sync_remote_id) REFERENCES sync_remotes (id) ON DELETE SET NULL'),
        ('fk_unit_groups_unit', 'unit_groups', 'FOREIGN KEY (unit_id) REFERENCES units (id) ON DELETE CASCADE'),
        ('fk_unit_groups_group', 'unit_groups', 'FOREIGN KEY (group_id) REFERENCES groups (id) ON DELETE CASCADE'),
        ('fk_unit_positions_unit', 'unit_positions', 'FOREIGN KEY (unit_id) REFERENCES units (id) ON DELETE CASCADE'),
        ('fk_unit_positions_recorded_by', 'unit_positions', 'FOREIGN KEY (recorded_by_id) REFERENCES users (id) ON DELETE SET NULL'),
        ('fk_units_status_requests', 'unit_status_requests', 'FOREIGN KEY (unit_id) REFERENCES units (id) ON DELETE CASCADE'),
        ('fk_unit_alarms_unit', 'unit_alarms', 'FOREIGN KEY (unit_id) REFERENCES units (id) ON DELETE CASCADE'),
        ('fk_unit_alarms_created_by', 'unit_alarms', 'FOREIGN KEY (created_by_id) REFERENCES users (id) ON DELETE SET NULL'),
        ('fk_unit_alarms_updated_by', 'unit_alarms', 'FOREIGN KEY (updated_by_id) REFERENCES users (id) ON DELETE SET NULL'),
        ('fk_audit_logs_actor', 'audit_logs', 'FOREIGN KEY (actor_id) REFERENCES users (id) ON DELETE SET NULL'),
        ('fk_api_keys_user', 'api_keys', 'FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE')
    ) AS t (name, tbl, def)
    LOOP
        IF NOT EXISTS (
            SELECT 1 FROM pg_constraint
            WHERE conname = fk.name AND connamespace = current_schema()::regnamespace
        ) THEN
            EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I %s', fk.tbl, fk.name, fk.def);
        END IF;
    END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- The baseline is the schema the GORM releases built: there is nothing
-- before it to go back to.
SELECT 1;
