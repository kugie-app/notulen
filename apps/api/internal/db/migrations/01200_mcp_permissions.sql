-- +goose Up
-- What a connected agent may do, ticked by the person who approved it on the
-- consent screen. NULL means everything the person's role and the plan allow
-- (service tokens, and connections made before permissions existed).
ALTER TABLE mcp_connections ADD COLUMN permissions text[];

-- +goose Down
ALTER TABLE mcp_connections DROP COLUMN permissions;
