-- name: InsertMCPClient :exec
INSERT INTO mcp_clients (id, name, redirect_uris) VALUES ($1, $2, $3);

-- name: GetMCPClient :one
SELECT * FROM mcp_clients WHERE id = $1;

-- name: InsertOAuthRequest :one
INSERT INTO mcp_oauth_requests (client_id, redirect_uri, resource, state, challenge, scope, csrf_hash, user_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id;

-- name: LockOAuthRequest :one
SELECT r.*, c.name AS client_name FROM mcp_oauth_requests r JOIN mcp_clients c ON c.id = r.client_id
WHERE r.id = $1 FOR UPDATE OF r;

-- name: GetOAuthRequest :one
SELECT r.*, c.name AS client_name, c.redirect_uris AS client_redirect_uris
FROM mcp_oauth_requests r JOIN mcp_clients c ON c.id = r.client_id
WHERE r.id = $1;

-- name: DenyOAuthRequest :exec
UPDATE mcp_oauth_requests SET status = 'denied' WHERE id = $1;

-- name: AuthorizeOAuthRequest :exec
UPDATE mcp_oauth_requests SET status = 'authorized', connection_id = $2, code_hash = $3,
  expires_at = now() + interval '2 minutes'
WHERE id = $1;

-- name: LockOAuthCode :one
SELECT * FROM mcp_oauth_requests WHERE code_hash = $1 AND status = 'authorized' FOR UPDATE;

-- name: UseOAuthCode :exec
UPDATE mcp_oauth_requests SET used_at = now() WHERE id = $1;

-- name: InsertMCPConnection :one
INSERT INTO mcp_connections (business_id, user_id, kind, client_id, name, token_hint, expires_at, permissions)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetLiveMCPConnection :one
SELECT * FROM mcp_connections
WHERE id = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now());

-- name: ListMCPConnections :many
SELECT c.*, u.name AS user_name, u.email AS user_email, cl.redirect_uris AS client_redirect_uris
FROM mcp_connections c JOIN users u ON u.id = c.user_id
LEFT JOIN mcp_clients cl ON cl.id = c.client_id
WHERE c.business_id = sqlc.arg(business_id)
  AND (sqlc.narg(user_id)::uuid IS NULL OR c.user_id = sqlc.narg(user_id))
  AND (sqlc.narg(kind)::text IS NULL OR c.kind = sqlc.narg(kind))
  AND c.revoked_at IS NULL
ORDER BY c.created_at DESC
LIMIT 200;

-- name: RevokeMCPConnection :execrows
UPDATE mcp_connections SET revoked_at = now()
WHERE id = sqlc.arg(id) AND business_id = sqlc.arg(business_id) AND revoked_at IS NULL
  AND (sqlc.narg(user_id)::uuid IS NULL OR user_id = sqlc.narg(user_id));

-- name: RevokeMCPConnectionByID :exec
UPDATE mcp_connections SET revoked_at = COALESCE(revoked_at, now()) WHERE id = $1;

-- name: TouchMCPConnection :exec
UPDATE mcp_connections SET last_used_at = now() WHERE id = $1;

-- name: InsertMCPToken :exec
INSERT INTO mcp_tokens (connection_id, token_hash, kind, resource, expires_at) VALUES ($1, $2, $3, $4, $5);

-- name: LockRefreshToken :one
SELECT * FROM mcp_tokens WHERE token_hash = $1 AND kind = 'refresh' FOR UPDATE;

-- name: UseMCPToken :exec
UPDATE mcp_tokens SET used_at = now() WHERE id = $1;

-- name: LookupBearerToken :one
SELECT t.connection_id, t.expires_at AS token_expires_at, c.business_id, c.user_id, c.name, c.kind, c.permissions
FROM mcp_tokens t JOIN mcp_connections c ON c.id = t.connection_id
WHERE t.token_hash = $1 AND t.kind IN ('access','service') AND t.resource = $2
  AND (t.expires_at IS NULL OR t.expires_at > now())
  AND c.revoked_at IS NULL AND (c.expires_at IS NULL OR c.expires_at > now());

-- name: GetConnectionByTokenHash :one
SELECT c.* FROM mcp_tokens t JOIN mcp_connections c ON c.id = t.connection_id WHERE t.token_hash = $1;
