-- +goose Up
-- "Perlu tindakan" history: GET /actions records each open action it sees
-- (status open, last_seen_at, the action as shown in snapshot). When a key
-- that was open no longer comes back from its source, the work was done:
-- status becomes done with resolved_at, and the "Selesai" list shows it for
-- 7 days.
ALTER TABLE action_states
    ADD COLUMN status       text        NOT NULL DEFAULT 'open' CHECK (status IN ('open','done')),
    ADD COLUMN last_seen_at timestamptz,
    ADD COLUMN resolved_at  timestamptz,
    ADD COLUMN snapshot     jsonb;
CREATE INDEX action_states_done_idx ON action_states (business_id, resolved_at) WHERE status = 'done';

-- +goose Down
DROP INDEX action_states_done_idx;
ALTER TABLE action_states DROP COLUMN snapshot, DROP COLUMN resolved_at, DROP COLUMN last_seen_at, DROP COLUMN status;
