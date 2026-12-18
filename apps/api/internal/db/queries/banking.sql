-- name: InsertBankTransfer :one
INSERT INTO bank_transfers (business_id, number, date, from_account_id, to_account_id, amount, fee, fee_account_id, memo)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: UpdateBankTransfer :one
UPDATE bank_transfers SET date = $3, from_account_id = $4, to_account_id = $5, amount = $6, fee = $7, fee_account_id = $8,
  memo = $9, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: GetBankTransfer :one
SELECT * FROM bank_transfers WHERE business_id = $1 AND id = $2;

-- name: VoidBankTransfer :exec
UPDATE bank_transfers SET voided_at = now(), updated_at = now() WHERE business_id = $1 AND id = $2;

-- name: InsertBankTransaction :one
INSERT INTO bank_transactions (business_id, kind, number, date, account_id, contact_id, memo, total)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: UpdateBankTransaction :one
UPDATE bank_transactions SET date = $3, account_id = $4, contact_id = $5, memo = $6, total = $7, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: GetBankTransaction :one
SELECT * FROM bank_transactions WHERE business_id = $1 AND id = $2;

-- name: VoidBankTransaction :exec
UPDATE bank_transactions SET voided_at = now(), updated_at = now() WHERE business_id = $1 AND id = $2;

-- name: InsertBankTransactionLine :one
INSERT INTO bank_transaction_lines (business_id, transaction_id, line_no, account_id, description, amount)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: DeleteBankTransactionLines :exec
DELETE FROM bank_transaction_lines WHERE business_id = $1 AND transaction_id = $2;

-- name: ListBankTransactionLines :many
SELECT * FROM bank_transaction_lines WHERE business_id = $1 AND transaction_id = $2 ORDER BY line_no;

-- name: InsertGiro :one
INSERT INTO giro_receivables (business_id, giro_number, bank_name, contact_id, amount, received_date, due_date, counter_account_id, memo)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetGiro :one
SELECT * FROM giro_receivables WHERE business_id = $1 AND id = $2;

-- name: GetGiroForUpdate :one
SELECT * FROM giro_receivables WHERE business_id = $1 AND id = $2 FOR UPDATE;

-- name: ListGiros :many
SELECT * FROM giro_receivables
WHERE business_id = $1 AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
ORDER BY due_date, giro_number;

-- name: SetGiroStatus :one
UPDATE giro_receivables SET status = $3, deposit_account_id = $4, cleared_date = $5, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: InsertStatementImport :one
INSERT INTO bank_statement_imports (business_id, account_id, attachment_id, file_name, format, rows_read, rows_imported, rows_duplicate, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: UpdateStatementImportCounts :exec
UPDATE bank_statement_imports SET rows_read = $2, rows_imported = $3, rows_duplicate = $4 WHERE id = $1;

-- name: InsertStatementLine :one
INSERT INTO bank_statement_lines (business_id, account_id, import_id, date, description, reference, amount, balance, hash)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (business_id, account_id, hash) DO NOTHING
RETURNING *;

-- name: GetStatementLine :one
SELECT * FROM bank_statement_lines WHERE business_id = $1 AND id = $2;

-- name: GetStatementLineForUpdate :one
SELECT * FROM bank_statement_lines WHERE business_id = $1 AND id = $2 FOR UPDATE;

-- name: SetStatementLineStatus :one
UPDATE bank_statement_lines SET status = $3, created_source_type = $4, created_source_id = $5, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: InsertStatementMatch :exec
INSERT INTO bank_statement_matches (business_id, statement_line_id, journal_line_id, created_by)
VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: DeleteStatementMatches :exec
DELETE FROM bank_statement_matches WHERE business_id = $1 AND statement_line_id = $2;

-- name: ListStatementMatchLines :many
SELECT journal_line_id FROM bank_statement_matches WHERE business_id = $1 AND statement_line_id = $2;

-- name: InsertBankRule :one
INSERT INTO bank_rules (business_id, name, bank_account_id, contains, direction, target_account_id, contact_id, priority, active)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: UpdateBankRule :one
UPDATE bank_rules SET name = $3, bank_account_id = $4, contains = $5, direction = $6, target_account_id = $7,
  contact_id = $8, priority = $9, active = $10, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: ListBankRules :many
SELECT * FROM bank_rules WHERE business_id = $1 ORDER BY priority, name;

-- name: DeleteBankRule :execrows
DELETE FROM bank_rules WHERE business_id = $1 AND id = $2;

-- name: InsertReconciliation :one
INSERT INTO bank_reconciliations (business_id, account_id, statement_end_date, statement_end_balance, created_by)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetReconciliation :one
SELECT * FROM bank_reconciliations WHERE business_id = $1 AND id = $2;

-- name: GetReconciliationForUpdate :one
SELECT * FROM bank_reconciliations WHERE business_id = $1 AND id = $2 FOR UPDATE;

-- name: ListReconciliations :many
SELECT * FROM bank_reconciliations
WHERE business_id = $1 AND (sqlc.narg('account_id')::uuid IS NULL OR account_id = sqlc.narg('account_id'))
ORDER BY statement_end_date DESC, created_at DESC;

-- name: SetReconciliationTotals :one
UPDATE bank_reconciliations SET statement_end_date = $3, statement_end_balance = $4, cleared_balance = $5, difference = $6,
  status = $7, completed_at = $8, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: DeleteReconciliation :exec
DELETE FROM bank_reconciliations WHERE business_id = $1 AND id = $2;

-- name: LatestCompletedReconciliation :one
SELECT * FROM bank_reconciliations
WHERE business_id = $1 AND account_id = $2 AND status = 'completed'
ORDER BY statement_end_date DESC, completed_at DESC
LIMIT 1;

-- name: InsertReconciliationLine :exec
INSERT INTO bank_reconciliation_lines (reconciliation_id, business_id, journal_line_id) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: DeleteReconciliationLine :exec
DELETE FROM bank_reconciliation_lines WHERE reconciliation_id = $1 AND journal_line_id = $2;

-- name: GetActionState :one
SELECT * FROM action_states WHERE business_id = $1 AND key = $2;

-- name: ListActionStates :many
SELECT * FROM action_states WHERE business_id = $1;

-- name: UpsertActionState :one
INSERT INTO action_states (business_id, key, snoozed_until, dismissed_at, updated_by)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (business_id, key) DO UPDATE SET snoozed_until = EXCLUDED.snoozed_until, dismissed_at = EXCLUDED.dismissed_at,
  updated_by = EXCLUDED.updated_by, updated_at = now()
RETURNING *;

-- name: DeleteActionState :execrows
DELETE FROM action_states WHERE business_id = $1 AND key = $2;
