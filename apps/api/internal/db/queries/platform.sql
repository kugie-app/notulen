-- name: CreateUser :one
INSERT INTO users (email, name, password_hash, locale)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: SetUserPassword :exec
UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1;

-- name: MarkEmailVerified :exec
UPDATE users SET email_verified_at = COALESCE(email_verified_at, now()), updated_at = now() WHERE id = $1;

-- name: UpdateUserProfile :one
UPDATE users SET name = $2, locale = $3, updated_at = now() WHERE id = $1 RETURNING *;

-- name: CreateAuthToken :exec
INSERT INTO auth_tokens (user_id, purpose, email, token_hash, expires_at)
VALUES ($1, $2, $3, $4, $5);

-- name: ConsumeAuthToken :one
UPDATE auth_tokens SET used_at = now()
WHERE token_hash = $1 AND purpose = $2 AND used_at IS NULL AND expires_at > now()
RETURNING user_id, email;

-- name: CreateBusiness :one
INSERT INTO businesses (name, sells, team_size, revenue_band, locale, created_by)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetBusiness :one
SELECT * FROM businesses WHERE id = $1;

-- name: UpdateBusinessProfile :one
UPDATE businesses SET
  name = $2, legal_name = $3, npwp = $4, nitku = $5, is_pkp = $6, pkp_since = $7,
  address = $8, city = $9, phone = $10, email = $11, fiscal_year_start = $12, locale = $13,
  updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UpdateInvoiceSettings :one
UPDATE businesses SET invoice_settings = $2, updated_at = now() WHERE id = $1 RETURNING *;

-- name: SetBusinessLogo :exec
UPDATE businesses SET logo_key = $2, updated_at = now() WHERE id = $1;

-- name: SetLockDate :exec
UPDATE businesses SET lock_date = $2, updated_at = now() WHERE id = $1;

-- name: SetPlan :one
UPDATE businesses SET plan = $2, plan_until = $3, updated_at = now() WHERE id = $1 RETURNING *;

-- name: SetBranding :one
UPDATE businesses SET custom_domain = $2, sender_email = $3, updated_at = now() WHERE id = $1 RETURNING *;

-- name: AddStorageUsed :one
UPDATE businesses SET storage_used_bytes = GREATEST(storage_used_bytes + $2, 0) WHERE id = $1 RETURNING storage_used_bytes;

-- name: CreateMembership :one
INSERT INTO memberships (business_id, user_id, role) VALUES ($1, $2, $3)
ON CONFLICT (business_id, user_id) DO UPDATE SET role = EXCLUDED.role, updated_at = now()
RETURNING *;

-- name: ListMyBusinesses :many
SELECT b.id, b.name, b.plan, b.locale, m.role, b.created_at
FROM memberships m JOIN businesses b ON b.id = m.business_id
WHERE m.user_id = $1
ORDER BY b.name;

-- name: ListMembers :many
SELECT m.id, m.user_id, m.role, m.permissions, m.backdate_limit_days, m.created_at, u.email, u.name
FROM memberships m JOIN users u ON u.id = m.user_id
WHERE m.business_id = $1
ORDER BY m.created_at;

-- name: UpdateMembership :one
UPDATE memberships SET role = $3, permissions = $4, updated_at = now()
WHERE business_id = $1 AND id = $2 RETURNING *;

-- name: DeleteMembership :execrows
DELETE FROM memberships WHERE business_id = $1 AND id = $2 AND role <> 'owner';

-- name: CountOwners :one
SELECT count(*) FROM memberships WHERE business_id = $1 AND role = 'owner';

-- name: CreateInvite :one
INSERT INTO invites (business_id, email, role, token_hash, invited_by, expires_at)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: ListInvites :many
SELECT * FROM invites WHERE business_id = $1 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > now()
ORDER BY created_at DESC;

-- name: GetInviteByToken :one
SELECT i.*, b.name AS business_name FROM invites i JOIN businesses b ON b.id = i.business_id
WHERE i.token_hash = $1 AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now();

-- name: AcceptInvite :exec
UPDATE invites SET accepted_at = now() WHERE id = $1;

-- name: RevokeInvite :execrows
UPDATE invites SET revoked_at = now() WHERE business_id = $1 AND id = $2 AND accepted_at IS NULL;

-- name: ListAudit :many
SELECT * FROM audit_log
WHERE business_id = $1
  AND (sqlc.narg('entity')::text IS NULL OR entity = sqlc.narg('entity'))
  AND (sqlc.narg('entity_id')::uuid IS NULL OR entity_id = sqlc.narg('entity_id'))
  AND (sqlc.narg('actor_type')::text IS NULL OR actor_type = sqlc.narg('actor_type'))
  AND (sqlc.narg('before_id')::bigint IS NULL OR id < sqlc.narg('before_id'))
ORDER BY id DESC
LIMIT $2;

-- name: CreateAttachment :one
INSERT INTO attachments (business_id, object_key, file_name, content_type, size_bytes, entity, entity_id, uploaded_by, sha256)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING *;

-- name: ListAttachments :many
SELECT * FROM attachments WHERE business_id = $1 AND entity = $2 AND entity_id = $3 ORDER BY created_at;

-- name: GetAttachment :one
SELECT * FROM attachments WHERE business_id = $1 AND id = $2;

-- name: DeleteAttachment :one
DELETE FROM attachments WHERE business_id = $1 AND id = $2 RETURNING *;
