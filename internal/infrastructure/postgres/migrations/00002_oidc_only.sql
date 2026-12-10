-- +goose Up
-- Sign-ins come from the OpenID provider now: local passwords and the login
-- sessions they started are gone. API tokens (sessions.api_token) stay.
DELETE FROM sessions WHERE NOT api_token;
ALTER TABLE users DROP COLUMN IF EXISTS password_hash;

-- The provider's back-channel logouts, received here or announced by another
-- service (tmd-kit logout). announced_at NULL marks one still to announce.
CREATE TABLE provider_logouts (
    id text PRIMARY KEY,
    issuer text NOT NULL,
    subject text NOT NULL DEFAULT '',
    sid text NOT NULL DEFAULT '',
    issued_at timestamptz NOT NULL,
    origin text NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    announced_at timestamptz
);
CREATE INDEX idx_provider_logouts_issued_at ON provider_logouts (issued_at);

-- +goose Down
DROP TABLE provider_logouts;
ALTER TABLE users ADD COLUMN password_hash text NOT NULL DEFAULT '';
