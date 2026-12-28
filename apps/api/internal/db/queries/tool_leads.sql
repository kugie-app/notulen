-- name: UpsertToolLead :one
-- Also locks the row until the transaction ends, so the email limit holds
-- when requests for one address arrive together.
INSERT INTO tool_leads AS l (email, company, first_tool, marketing, marketing_version, marketing_at)
VALUES (sqlc.arg(email), sqlc.arg(company), sqlc.arg(tool), sqlc.arg(marketing)::boolean,
        CASE WHEN sqlc.arg(marketing)::boolean THEN sqlc.arg(consent_version)::text ELSE '' END,
        CASE WHEN sqlc.arg(marketing)::boolean THEN now() END)
ON CONFLICT (email) DO UPDATE SET
  company           = EXCLUDED.company,
  marketing         = l.marketing OR EXCLUDED.marketing,
  marketing_version = CASE WHEN EXCLUDED.marketing THEN EXCLUDED.marketing_version ELSE l.marketing_version END,
  marketing_at      = CASE WHEN EXCLUDED.marketing THEN EXCLUDED.marketing_at ELSE l.marketing_at END,
  unsubscribed_at   = CASE WHEN EXCLUDED.marketing THEN NULL ELSE l.unsubscribed_at END,
  last_contact_at   = now()
RETURNING id;

-- name: CountToolLeadEmails :one
SELECT count(*) FROM tool_lead_downloads d JOIN tool_leads l ON l.id = d.lead_id
WHERE l.email = sqlc.arg(email) AND d.emailed AND d.created_at > now() - interval '24 hours';

-- name: InsertToolLeadDownload :exec
INSERT INTO tool_lead_downloads (lead_id, tool, variant, format, emailed) VALUES ($1, $2, $3, $4, $5);

-- name: TouchToolLead :execrows
UPDATE tool_leads SET last_contact_at = now() WHERE id = $1;

-- name: UnsubscribeToolLead :exec
UPDATE tool_leads SET unsubscribed_at = COALESCE(unsubscribed_at, now()) WHERE id = $1;

-- name: MarkToolLeadRefused :exec
UPDATE tool_leads SET email_refused_at = now() WHERE id = $1;

-- name: ConvertToolLead :exec
UPDATE tool_leads SET converted_user_id = sqlc.arg(user_id)::uuid, converted_at = now()
WHERE email = sqlc.arg(email) AND converted_at IS NULL;

-- name: ListToolLeads :many
SELECT l.*, d.downloads, d.tools, count(*) OVER () AS total
FROM tool_leads l
CROSS JOIN LATERAL (
  SELECT count(*) AS downloads, COALESCE(array_agg(DISTINCT x.tool), '{}')::text[] AS tools
  FROM tool_lead_downloads x WHERE x.lead_id = l.id
) d
WHERE (sqlc.arg(tool)::text = '' OR sqlc.arg(tool) = ANY (d.tools))
  AND (NOT sqlc.arg(subscribed)::boolean OR (l.marketing AND l.unsubscribed_at IS NULL))
  AND (sqlc.narg(converted)::boolean IS NULL OR (l.converted_at IS NOT NULL) = sqlc.narg(converted))
  AND (sqlc.arg(search)::text = '' OR strpos(lower(l.email::text), lower(sqlc.arg(search))) > 0
       OR strpos(lower(l.company), lower(sqlc.arg(search))) > 0)
ORDER BY l.created_at DESC, l.id
LIMIT sqlc.narg(lim)::int;

-- name: DeleteToolLead :execrows
DELETE FROM tool_leads WHERE id = $1;

-- name: DeleteOldToolLeads :execrows
DELETE FROM tool_leads WHERE last_contact_at < sqlc.arg(before)::timestamptz;
