-- +goose Up
-- An account with alarms_only is a third-party system that receives alarms:
-- whatever it authenticates with, it may only follow the alarm stream
-- (GET /api/alarms/events).
ALTER TABLE users ADD COLUMN alarms_only boolean NOT NULL DEFAULT false;

-- +goose Down
-- Without the column these accounts would get the rights of any other, so
-- they and their tokens go. tmd-kit's table may be gone already.
-- +goose StatementBegin
DO $$
BEGIN
    IF to_regclass('api_tokens') IS NOT NULL THEN
        DELETE FROM api_tokens WHERE owner IN (SELECT username FROM users WHERE alarms_only);
    END IF;
END
$$;
-- +goose StatementEnd
DELETE FROM users WHERE alarms_only;
ALTER TABLE users DROP COLUMN alarms_only;
