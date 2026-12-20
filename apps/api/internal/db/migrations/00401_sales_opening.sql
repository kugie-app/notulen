-- +goose Up
-- Opening invoices are the customer receivables entered with the opening
-- balances (set_opening_balances with contact_id): real open invoices, so
-- ageing shows them and payments apply, replaced when the set is re-entered.
ALTER TABLE sales_invoices ADD COLUMN is_opening boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE sales_invoices DROP COLUMN is_opening;
