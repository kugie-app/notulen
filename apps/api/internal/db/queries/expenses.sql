-- name: InsertExpense :one
INSERT INTO expenses (business_id, number, date, contact_id, pay_later, pay_from_account_id, payment_method, due_date,
  payment_terms_days, prices_include_tax, transaction_code, memo, subtotal, dpp, ppn, total, withholding, amount_due,
  amount_paid, status, recurring_id, created_by, department_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23)
RETURNING *;

-- name: UpdateExpense :one
UPDATE expenses SET date = $3, contact_id = $4, pay_later = $5, pay_from_account_id = $6, payment_method = $7,
  due_date = $8, payment_terms_days = $9, prices_include_tax = $10, transaction_code = $11, memo = $12, subtotal = $13,
  dpp = $14, ppn = $15, total = $16, withholding = $17, amount_due = $18, amount_paid = $19, status = $20, department_id = $21, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: GetExpense :one
SELECT * FROM expenses WHERE business_id = $1 AND id = $2;

-- name: GetExpenseForUpdate :one
SELECT * FROM expenses WHERE business_id = $1 AND id = $2 FOR UPDATE;

-- name: SetExpensePaid :exec
UPDATE expenses SET amount_paid = $3, status = $4, updated_at = now() WHERE business_id = $1 AND id = $2;

-- name: VoidExpense :exec
UPDATE expenses SET status = 'void', voided_at = now(), updated_at = now() WHERE business_id = $1 AND id = $2;

-- name: InsertExpenseLine :one
INSERT INTO expense_lines (business_id, expense_id, line_no, account_id, description, amount, tax_ids, ppn_creditable, dpp, ppn, total)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: DeleteExpenseLines :exec
DELETE FROM expense_lines WHERE business_id = $1 AND expense_id = $2;

-- name: ListExpenseLines :many
SELECT * FROM expense_lines WHERE business_id = $1 AND expense_id = $2 ORDER BY line_no;

-- name: InsertExpenseWithholding :one
INSERT INTO expense_withholdings (business_id, expense_id, tax_id, kind, object_code, object_name, base, rate, amount, slip_number, slip_date)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: DeleteExpenseWithholdings :exec
DELETE FROM expense_withholdings WHERE business_id = $1 AND expense_id = $2;

-- name: ListExpenseWithholdings :many
SELECT * FROM expense_withholdings WHERE business_id = $1 AND expense_id = $2 ORDER BY kind, object_code;

-- name: SetWithholdingSlip :one
UPDATE expense_withholdings SET slip_number = $3, slip_date = $4
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: InsertExpensePayment :one
INSERT INTO expense_payments (business_id, number, expense_id, date, account_id, amount, memo)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetExpensePayment :one
SELECT * FROM expense_payments WHERE business_id = $1 AND id = $2;

-- name: ListExpensePayments :many
SELECT * FROM expense_payments WHERE business_id = $1 AND expense_id = $2 ORDER BY date, created_at;

-- name: SumLiveExpensePayments :one
SELECT COALESCE(sum(amount), 0)::numeric(20,2) FROM expense_payments
WHERE business_id = $1 AND expense_id = $2 AND voided_at IS NULL;

-- name: VoidExpensePayment :exec
UPDATE expense_payments SET voided_at = now() WHERE business_id = $1 AND id = $2;

-- name: InsertExpenseRecurring :one
INSERT INTO expense_recurring (business_id, name, template, day_of_month, next_run, end_date, active)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdateExpenseRecurring :one
UPDATE expense_recurring SET name = $3, template = $4, day_of_month = $5, next_run = $6, end_date = $7, active = $8, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: GetExpenseRecurring :one
SELECT * FROM expense_recurring WHERE business_id = $1 AND id = $2;

-- name: ListExpenseRecurring :many
SELECT * FROM expense_recurring WHERE business_id = $1 ORDER BY name;

-- name: DeleteExpenseRecurring :execrows
DELETE FROM expense_recurring WHERE business_id = $1 AND id = $2;

-- name: DueExpenseRecurring :many
SELECT * FROM expense_recurring WHERE active AND next_run <= $1 ORDER BY business_id, next_run
FOR UPDATE SKIP LOCKED;

-- name: AdvanceExpenseRecurring :exec
UPDATE expense_recurring SET next_run = $2, active = $3, last_run_at = now(), last_error = $4, updated_at = now()
WHERE id = $1;
