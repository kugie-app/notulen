-- +goose Up
-- Suppliers that always issue an invoice: their bills need its number.
ALTER TABLE contacts ADD COLUMN requires_invoice_number boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE contacts DROP COLUMN requires_invoice_number;
