-- +goose Up
-- Opening bills: supplier payables entered with the opening balances.
ALTER TABLE purchase_bills ADD COLUMN is_opening boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE purchase_bills DROP COLUMN is_opening;
