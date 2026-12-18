-- name: InsertEmailLog :one
INSERT INTO email_log (business_id, kind, entity, entity_id, to_addresses, cc_addresses, from_address, subject, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: ListEmailLog :many
SELECT * FROM email_log
WHERE business_id = sqlc.arg(business_id)
  AND (sqlc.narg(entity)::text IS NULL OR entity = sqlc.narg(entity))
  AND (sqlc.narg(entity_id)::uuid IS NULL OR entity_id = sqlc.narg(entity_id))
  AND (sqlc.narg(before)::timestamptz IS NULL OR created_at < sqlc.narg(before))
ORDER BY created_at DESC
LIMIT sqlc.arg(lim);

-- name: MarkEmailSent :exec
UPDATE email_log SET status = 'sent', provider_message_id = $2, sent_at = now(), error = '' WHERE id = $1;

-- name: MarkEmailFailed :exec
UPDATE email_log SET status = 'failed', error = $2 WHERE id = $1;

-- name: CountEmailsSince :one
SELECT count(*) FROM email_log WHERE business_id = $1 AND created_at >= $2;

-- name: SetBrandingAndSender :one
UPDATE businesses SET custom_domain = $2, sender_email = $3,
  sender_domain_verified = sender_domain_verified AND sender_email = $3,
  updated_at = now()
WHERE id = $1 RETURNING *;

-- name: SetSenderDomainVerified :one
UPDATE businesses SET sender_domain_verified = $2, updated_at = now() WHERE id = $1 RETURNING *;

-- name: DowngradeExpiredPlans :many
UPDATE businesses SET plan = 'free', plan_until = NULL, updated_at = now()
WHERE plan = 'pro' AND plan_until IS NOT NULL AND plan_until < sqlc.arg(today)::date
RETURNING id, name;

-- name: PlansExpiringOn :many
SELECT b.id, b.name, b.locale, b.plan_until, u.email AS owner_email, u.name AS owner_name
FROM businesses b
JOIN LATERAL (
  SELECT m.user_id FROM memberships m WHERE m.business_id = b.id AND m.role = 'owner' ORDER BY m.created_at LIMIT 1
) o ON true
JOIN users u ON u.id = o.user_id
WHERE b.plan = 'pro' AND b.plan_until = sqlc.arg(day)::date
  AND (b.plan_reminder_for IS NULL OR b.plan_reminder_for <> b.plan_until);

-- name: MarkPlanReminded :exec
UPDATE businesses SET plan_reminder_for = plan_until WHERE id = $1;
