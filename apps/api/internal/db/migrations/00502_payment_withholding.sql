-- +goose Up
-- PPh withheld when a bill is paid instead of when it is recorded. The slip
-- row is the same as for a bill; payment_id says which payment withheld it.
ALTER TABLE purchase_withholdings ADD COLUMN payment_id uuid REFERENCES purchase_payments(id) ON DELETE CASCADE;
ALTER TABLE purchase_withholdings DROP CONSTRAINT purchase_withholdings_bill_id_tax_id_key;
CREATE UNIQUE INDEX purchase_withholdings_bill_tax_key ON purchase_withholdings (bill_id, tax_id) WHERE payment_id IS NULL;
CREATE UNIQUE INDEX purchase_withholdings_payment_tax_key ON purchase_withholdings (payment_id, bill_id, tax_id) WHERE payment_id IS NOT NULL;

-- What the withholding settles on the bill, next to the cash and discount.
ALTER TABLE purchase_payment_allocations ADD COLUMN withheld numeric(20,2) NOT NULL DEFAULT 0 CHECK (withheld >= 0);
ALTER TABLE purchase_payment_allocations DROP CONSTRAINT purchase_payment_allocations_check;
ALTER TABLE purchase_payment_allocations ADD CONSTRAINT purchase_payment_allocations_check CHECK (amount + discount + withheld > 0);
ALTER TABLE purchase_payments ADD COLUMN withheld numeric(20,2) NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE purchase_payments DROP COLUMN withheld;
ALTER TABLE purchase_payment_allocations DROP CONSTRAINT purchase_payment_allocations_check;
DELETE FROM purchase_payment_allocations WHERE amount + discount = 0;
ALTER TABLE purchase_payment_allocations DROP COLUMN withheld;
ALTER TABLE purchase_payment_allocations ADD CONSTRAINT purchase_payment_allocations_check CHECK (amount + discount > 0);
DROP INDEX purchase_withholdings_payment_tax_key;
DROP INDEX purchase_withholdings_bill_tax_key;
DELETE FROM purchase_withholdings WHERE payment_id IS NOT NULL;
ALTER TABLE purchase_withholdings ADD CONSTRAINT purchase_withholdings_bill_id_tax_id_key UNIQUE (bill_id, tax_id);
ALTER TABLE purchase_withholdings DROP COLUMN payment_id;
