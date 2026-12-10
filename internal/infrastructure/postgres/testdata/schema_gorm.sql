-- The schema the last GORM release (AutoMigrate plus its raw-SQL indexes)
-- left behind, as pg_dump --schema-only wrote it. TestMigrateAdoptsGormSchema
-- loads it into an isolated schema, so table names are unqualified and land
-- on the search_path.
CREATE TABLE api_keys (
    id uuid NOT NULL,
    user_id bigint NOT NULL,
    name text NOT NULL,
    public_key_pem text NOT NULL,
    created_at timestamp with time zone,
    last_used_at timestamp with time zone
);
CREATE TABLE audit_logs (
    id bigint NOT NULL,
    created_at timestamp with time zone,
    actor_id bigint,
    actor_name text DEFAULT ''::text NOT NULL,
    action text NOT NULL,
    target_type text DEFAULT ''::text NOT NULL,
    target_id text DEFAULT ''::text NOT NULL,
    target_name text DEFAULT ''::text NOT NULL,
    details jsonb,
    remote_addr text DEFAULT ''::text NOT NULL
);
CREATE SEQUENCE audit_logs_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE audit_logs_id_seq OWNED BY audit_logs.id;
CREATE TABLE groups (
    id bigint NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
CREATE SEQUENCE groups_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE groups_id_seq OWNED BY groups.id;
CREATE TABLE sessions (
    id bigint NOT NULL,
    token_hash text NOT NULL,
    user_id bigint NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    api_token boolean DEFAULT false NOT NULL,
    name text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone
);
CREATE SEQUENCE sessions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE sessions_id_seq OWNED BY sessions.id;
CREATE TABLE settings (
    key text NOT NULL,
    value text NOT NULL,
    updated_at timestamp with time zone
);
CREATE TABLE sync_remotes (
    id uuid NOT NULL,
    name text NOT NULL,
    base_url text NOT NULL,
    poll_interval_sec bigint NOT NULL,
    enabled boolean NOT NULL,
    last_sync_at timestamp with time zone,
    last_sync_status text DEFAULT ''::text NOT NULL,
    last_sync_error text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
CREATE TABLE unit_alarms (
    id uuid NOT NULL,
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
CREATE TABLE unit_groups (
    unit_id uuid NOT NULL,
    group_id bigint NOT NULL
);
CREATE TABLE unit_positions (
    id bigint NOT NULL,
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
CREATE SEQUENCE unit_positions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE unit_positions_id_seq OWNED BY unit_positions.id;
CREATE TABLE unit_status_requests (
    unit_id uuid NOT NULL,
    code smallint NOT NULL,
    "timestamp" timestamp with time zone NOT NULL,
    acknowledged_at timestamp with time zone,
    acknowledged_by text
);
CREATE TABLE units (
    id uuid NOT NULL,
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
CREATE TABLE user_groups (
    user_id bigint NOT NULL,
    group_id bigint NOT NULL
);
CREATE TABLE users (
    id bigint NOT NULL,
    username text NOT NULL,
    password_hash text NOT NULL,
    is_admin boolean DEFAULT false NOT NULL,
    oidc_issuer text,
    oidc_subject text,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
CREATE SEQUENCE users_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE users_id_seq OWNED BY users.id;
ALTER TABLE ONLY audit_logs ALTER COLUMN id SET DEFAULT nextval('audit_logs_id_seq'::regclass);
ALTER TABLE ONLY groups ALTER COLUMN id SET DEFAULT nextval('groups_id_seq'::regclass);
ALTER TABLE ONLY sessions ALTER COLUMN id SET DEFAULT nextval('sessions_id_seq'::regclass);
ALTER TABLE ONLY unit_positions ALTER COLUMN id SET DEFAULT nextval('unit_positions_id_seq'::regclass);
ALTER TABLE ONLY users ALTER COLUMN id SET DEFAULT nextval('users_id_seq'::regclass);
ALTER TABLE ONLY api_keys
    ADD CONSTRAINT api_keys_pkey PRIMARY KEY (id);
ALTER TABLE ONLY audit_logs
    ADD CONSTRAINT audit_logs_pkey PRIMARY KEY (id);
ALTER TABLE ONLY groups
    ADD CONSTRAINT groups_pkey PRIMARY KEY (id);
ALTER TABLE ONLY sessions
    ADD CONSTRAINT sessions_pkey PRIMARY KEY (id);
ALTER TABLE ONLY settings
    ADD CONSTRAINT settings_pkey PRIMARY KEY (key);
ALTER TABLE ONLY sync_remotes
    ADD CONSTRAINT sync_remotes_pkey PRIMARY KEY (id);
ALTER TABLE ONLY unit_alarms
    ADD CONSTRAINT unit_alarms_pkey PRIMARY KEY (id);
ALTER TABLE ONLY unit_groups
    ADD CONSTRAINT unit_groups_pkey PRIMARY KEY (unit_id, group_id);
ALTER TABLE ONLY unit_positions
    ADD CONSTRAINT unit_positions_pkey PRIMARY KEY (id);
ALTER TABLE ONLY unit_status_requests
    ADD CONSTRAINT unit_status_requests_pkey PRIMARY KEY (unit_id, code);
ALTER TABLE ONLY units
    ADD CONSTRAINT units_pkey PRIMARY KEY (id);
ALTER TABLE ONLY user_groups
    ADD CONSTRAINT user_groups_pkey PRIMARY KEY (user_id, group_id);
ALTER TABLE ONLY users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);
CREATE INDEX idx_api_keys_user_id ON api_keys USING btree (user_id);
CREATE INDEX idx_audit_logs_action ON audit_logs USING btree (action);
CREATE INDEX idx_audit_logs_actor_id ON audit_logs USING btree (actor_id);
CREATE INDEX idx_audit_logs_created_at ON audit_logs USING btree (created_at);
CREATE INDEX idx_audit_logs_target ON audit_logs USING btree (target_type, target_id);
CREATE UNIQUE INDEX idx_groups_name ON groups USING btree (name);
CREATE INDEX idx_sessions_expires_at ON sessions USING btree (expires_at);
CREATE UNIQUE INDEX idx_sessions_token_hash ON sessions USING btree (token_hash);
CREATE INDEX idx_sessions_user_id ON sessions USING btree (user_id);
CREATE UNIQUE INDEX idx_unit_alarms_unit_reference ON unit_alarms USING btree (unit_id, reference_id) WHERE (reference_id IS NOT NULL);
CREATE INDEX idx_unit_alarms_unit_timestamp ON unit_alarms USING btree (unit_id, "timestamp" DESC);
CREATE INDEX idx_unit_groups_group_id ON unit_groups USING btree (group_id);
CREATE INDEX idx_unit_positions_unit_timestamp ON unit_positions USING btree (unit_id, "timestamp" DESC);
CREATE UNIQUE INDEX idx_units_name ON units USING btree (name);
CREATE INDEX idx_units_sync_remote_id ON units USING btree (sync_remote_id);
CREATE INDEX idx_user_groups_group_id ON user_groups USING btree (group_id);
CREATE UNIQUE INDEX idx_users_oidc_identity ON users USING btree (oidc_issuer, oidc_subject);
CREATE INDEX idx_users_oidc_subject ON users USING btree (oidc_subject) WHERE (oidc_subject IS NOT NULL);
CREATE UNIQUE INDEX idx_users_username ON users USING btree (username);
ALTER TABLE ONLY api_keys
    ADD CONSTRAINT fk_api_keys_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE ONLY audit_logs
    ADD CONSTRAINT fk_audit_logs_actor FOREIGN KEY (actor_id) REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE ONLY sessions
    ADD CONSTRAINT fk_sessions_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE ONLY unit_alarms
    ADD CONSTRAINT fk_unit_alarms_created_by FOREIGN KEY (created_by_id) REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE ONLY unit_alarms
    ADD CONSTRAINT fk_unit_alarms_unit FOREIGN KEY (unit_id) REFERENCES units(id) ON DELETE CASCADE;
ALTER TABLE ONLY unit_alarms
    ADD CONSTRAINT fk_unit_alarms_updated_by FOREIGN KEY (updated_by_id) REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE ONLY unit_groups
    ADD CONSTRAINT fk_unit_groups_group FOREIGN KEY (group_id) REFERENCES groups(id) ON DELETE CASCADE;
ALTER TABLE ONLY unit_groups
    ADD CONSTRAINT fk_unit_groups_unit FOREIGN KEY (unit_id) REFERENCES units(id) ON DELETE CASCADE;
ALTER TABLE ONLY unit_positions
    ADD CONSTRAINT fk_unit_positions_recorded_by FOREIGN KEY (recorded_by_id) REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE ONLY unit_positions
    ADD CONSTRAINT fk_unit_positions_unit FOREIGN KEY (unit_id) REFERENCES units(id) ON DELETE CASCADE;
ALTER TABLE ONLY units
    ADD CONSTRAINT fk_units_created_by FOREIGN KEY (created_by_id) REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE ONLY unit_status_requests
    ADD CONSTRAINT fk_units_status_requests FOREIGN KEY (unit_id) REFERENCES units(id) ON DELETE CASCADE;
ALTER TABLE ONLY units
    ADD CONSTRAINT fk_units_sync_remote FOREIGN KEY (sync_remote_id) REFERENCES sync_remotes(id) ON DELETE SET NULL;
ALTER TABLE ONLY units
    ADD CONSTRAINT fk_units_updated_by FOREIGN KEY (updated_by_id) REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE ONLY user_groups
    ADD CONSTRAINT fk_user_groups_group FOREIGN KEY (group_id) REFERENCES groups(id) ON DELETE CASCADE;
ALTER TABLE ONLY user_groups
    ADD CONSTRAINT fk_user_groups_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
