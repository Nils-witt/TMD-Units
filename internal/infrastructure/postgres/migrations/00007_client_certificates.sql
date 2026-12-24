-- +goose Up
-- By what a client certificate finds an account: the email address of its last
-- access token ('' until the next sign-in; not unique, as the provider decides
-- who has which), and when the directory disabled the user: until they sign in
-- with a newer access token, no certificate finds the account.
ALTER TABLE users ADD COLUMN email text NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN disabled_at timestamptz;

-- +goose Down
ALTER TABLE users DROP COLUMN disabled_at;
ALTER TABLE users DROP COLUMN email;
