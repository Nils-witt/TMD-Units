-- +goose Up
-- The API tokens move to tmd-kit (unification plan §4.1, D40): the tokens
-- signed with JWT_SECRET stop working and are dropped, not carried over, and
-- users issue new ones. They were the last rows of sessions (00002 removed
-- the sign-ins), so the table goes. tmd-kit's migrations (tokens.Migrate, run
-- right after these) create api_tokens, mcp_tokens and mcp_token_scopes.
DROP TABLE sessions;

-- +goose Down
-- Back to the sessions table as the baseline created it, empty: the tokens
-- issued since are gone, and the old ones were dropped for good. tmd-kit's
-- tables go with their version table, so that tokens.Migrate creates them
-- afresh after the next Up.
DROP TABLE IF EXISTS mcp_token_scopes;
DROP TABLE IF EXISTS mcp_tokens;
DROP TABLE IF EXISTS api_tokens;
DROP TABLE IF EXISTS tmd_kit_tokens_goose_db_version;

CREATE TABLE sessions (
    id bigserial PRIMARY KEY,
    token_hash text NOT NULL,
    user_id bigint NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    api_token boolean NOT NULL DEFAULT false,
    name text NOT NULL DEFAULT '',
    created_at timestamp with time zone,
    CONSTRAINT fk_sessions_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX idx_sessions_token_hash ON sessions (token_hash);
CREATE INDEX idx_sessions_user_id ON sessions (user_id);
CREATE INDEX idx_sessions_expires_at ON sessions (expires_at);
