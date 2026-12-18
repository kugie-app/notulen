-- name: InsertAccount :one
INSERT INTO accounts (business_id, code, name, name_en, category, parent_id, is_header, description, bank_name, bank_account_number, bank_account_holder)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: UpdateAccount :one
UPDATE accounts SET code = $3, name = $4, name_en = $5, parent_id = $6, is_header = $7, description = $8,
  bank_name = $9, bank_account_number = $10, bank_account_holder = $11, is_archived = $12, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: GetAccount :one
SELECT * FROM accounts WHERE business_id = $1 AND id = $2;

-- name: GetAccountByCode :one
SELECT * FROM accounts WHERE business_id = $1 AND code = $2;

-- name: ListAccounts :many
SELECT * FROM accounts WHERE business_id = $1 ORDER BY code;

-- name: AccountHasLines :one
SELECT EXISTS (SELECT 1 FROM journal_lines WHERE business_id = $1 AND account_id = $2);

-- name: DeleteAccount :execrows
DELETE FROM accounts WHERE business_id = $1 AND id = $2;

-- name: UpsertMapping :exec
INSERT INTO account_mappings (business_id, key, account_id) VALUES ($1, $2, $3)
ON CONFLICT (business_id, key) DO UPDATE SET account_id = EXCLUDED.account_id, updated_at = now();

-- name: GetMapping :one
SELECT account_id, used_at FROM account_mappings WHERE business_id = $1 AND key = $2;

-- name: MarkMappingUsed :exec
UPDATE account_mappings SET used_at = now() WHERE business_id = $1 AND key = $2 AND used_at IS NULL;

-- name: ListMappings :many
SELECT m.key, m.account_id, m.used_at, a.code, a.name, a.name_en
FROM account_mappings m JOIN accounts a ON a.id = m.account_id
WHERE m.business_id = $1 ORDER BY m.key;

-- name: InsertEntry :one
INSERT INTO journal_entries (business_id, number, date, source_type, source_id, source_number, memo, reversal_of, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: InsertLine :exec
INSERT INTO journal_lines (entry_id, business_id, line_no, account_id, debit, credit, contact_id, description)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: SetReversedBy :exec
UPDATE journal_entries SET reversed_by = $3 WHERE business_id = $1 AND id = $2;

-- name: GetEntry :one
SELECT * FROM journal_entries WHERE business_id = $1 AND id = $2;

-- name: ListEntryLines :many
SELECT l.*, a.code AS account_code, a.name AS account_name, a.name_en AS account_name_en
FROM journal_lines l JOIN accounts a ON a.id = l.account_id
WHERE l.entry_id = $1 ORDER BY l.line_no;

-- name: ActiveEntriesForSource :many
SELECT * FROM journal_entries
WHERE business_id = $1 AND source_type = $2 AND source_id = $3 AND reversed_by IS NULL AND reversal_of IS NULL
ORDER BY created_at;

-- name: ListEntries :many
SELECT e.*,
  (SELECT COALESCE(sum(debit),0)::numeric FROM journal_lines l WHERE l.entry_id = e.id) AS total
FROM journal_entries e
WHERE e.business_id = $1
  AND e.date BETWEEN sqlc.arg('from')::date AND sqlc.arg('to')::date
  AND (sqlc.narg('source_type')::text IS NULL OR e.source_type = sqlc.narg('source_type'))
ORDER BY e.date DESC, e.number DESC
LIMIT $2 OFFSET $3;

-- name: InsertYearClose :exec
INSERT INTO fiscal_year_closes (business_id, year_end, entry_id, closed_by) VALUES ($1, $2, $3, $4);

-- name: ListYearCloses :many
SELECT * FROM fiscal_year_closes WHERE business_id = $1 ORDER BY year_end DESC;
