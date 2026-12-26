-- +goose Up
-- Purchase requests with approval, budgets and approval reminders (PRO-2026).

-- What an employee asks the business to buy. Separate from purchase_orders:
-- those are synced to everyone who may see purchases, and a request is only
-- for its author and approvers. The last approval creates the order, with the
-- number the request got when it was first sent.
CREATE TABLE purchase_requests (
    id            uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id   uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number        text          NOT NULL DEFAULT '', -- a purchase order number, given on first submission
    user_id       uuid          REFERENCES users(id) ON DELETE SET NULL,
    department_id uuid,
    title         text          NOT NULL DEFAULT '', -- the first line, for lists and emails
    reason        text          NOT NULL DEFAULT '',
    supplier_id   uuid,
    supplier_name text          NOT NULL DEFAULT '', -- a supplier that isn't a contact yet
    needed_by     date,
    ppn           text          NOT NULL DEFAULT 'none' CHECK (ppn IN ('none','excluded','included')),
    transaction_code text       NOT NULL DEFAULT '04', -- the supplier's, when sent
    status        text          NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','waiting','returned','rejected','approved')),
    subtotal      numeric(20,2) NOT NULL DEFAULT 0,
    dpp           numeric(20,2) NOT NULL DEFAULT 0,
    ppn_amount    numeric(20,2) NOT NULL DEFAULT 0,
    total         numeric(20,2) NOT NULL DEFAULT 0,
    over_budget   boolean       NOT NULL DEFAULT false, -- as it was when sent
    submitted_at  timestamptz,
    approved_on   date,
    created_at    timestamptz   NOT NULL DEFAULT now(),
    updated_at    timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, department_id) REFERENCES departments (business_id, id),
    FOREIGN KEY (business_id, supplier_id) REFERENCES contacts (business_id, id)
);
CREATE UNIQUE INDEX purchase_requests_number_idx ON purchase_requests (business_id, number) WHERE number <> '';
CREATE INDEX purchase_requests_user_idx ON purchase_requests (business_id, user_id, created_at DESC);
CREATE INDEX purchase_requests_status_idx ON purchase_requests (business_id, status);

CREATE TABLE purchase_request_lines (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid          NOT NULL,
    request_id  uuid          NOT NULL,
    line_no     integer       NOT NULL,
    category_id uuid,
    account_id  uuid,         -- the category's, set when submitted
    description text          NOT NULL DEFAULT '',
    qty         numeric(20,4) NOT NULL DEFAULT 0 CHECK (qty >= 0),
    unit_id     uuid,
    unit_price  numeric(20,4) NOT NULL DEFAULT 0 CHECK (unit_price >= 0),
    amount      numeric(20,2) NOT NULL DEFAULT 0, -- qty x price, as typed
    cost        numeric(20,2) NOT NULL DEFAULT 0, -- what it costs the business: no creditable PPN
    FOREIGN KEY (business_id, request_id) REFERENCES purchase_requests (business_id, id) ON DELETE CASCADE,
    FOREIGN KEY (business_id, category_id) REFERENCES expense_categories (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, unit_id) REFERENCES units (business_id, id)
);
CREATE INDEX purchase_request_lines_doc_idx ON purchase_request_lines (request_id, line_no);

-- An order that came from a request can't be changed to cost more than was approved.
ALTER TABLE purchase_orders
    ADD COLUMN request_id     uuid,
    ADD COLUMN approved_total numeric(20,2),
    ADD CONSTRAINT purchase_orders_request_fkey FOREIGN KEY (business_id, request_id) REFERENCES purchase_requests (business_id, id);
CREATE UNIQUE INDEX purchase_orders_request_idx ON purchase_orders (business_id, request_id) WHERE request_id IS NOT NULL;

-- A monthly amount per department and category. It counts from its month until
-- the next row; a row without an amount stops the budget.
CREATE TABLE budgets (
    business_id   uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    department_id uuid          NOT NULL,
    category_id   uuid          NOT NULL,
    month         date          NOT NULL CHECK (extract(day FROM month) = 1),
    amount        numeric(20,2) CHECK (amount >= 0),
    updated_at    timestamptz   NOT NULL DEFAULT now(),
    PRIMARY KEY (business_id, department_id, category_id, month),
    FOREIGN KEY (business_id, department_id) REFERENCES departments (business_id, id),
    FOREIGN KEY (business_id, category_id) REFERENCES expense_categories (business_id, id)
);

ALTER TABLE reimbursements ADD COLUMN over_budget boolean NOT NULL DEFAULT false;
-- Which department's budget a direct expense counts against.
ALTER TABLE expenses ADD COLUMN department_id uuid,
    ADD CONSTRAINT expenses_department_fkey FOREIGN KEY (business_id, department_id) REFERENCES departments (business_id, id);

ALTER TABLE approval_settings
    ADD COLUMN purchase_tiers    jsonb, -- null = the defaults
    ADD COLUMN over_budget_owner boolean NOT NULL DEFAULT true,
    ADD COLUMN remind_approvers  boolean NOT NULL DEFAULT true;

ALTER TABLE approval_steps
    ADD COLUMN waiting_since timestamptz,
    ADD COLUMN reminded_at   timestamptz;
UPDATE approval_steps s SET waiting_since = GREATEST(s.created_at,
    (SELECT max(p.decided_at) FROM approval_steps p WHERE p.business_id = s.business_id AND p.entity = s.entity AND p.entity_id = s.entity_id))
WHERE s.status = 'waiting';

-- +goose Down
ALTER TABLE approval_steps DROP COLUMN waiting_since, DROP COLUMN reminded_at;
ALTER TABLE approval_settings DROP COLUMN purchase_tiers, DROP COLUMN over_budget_owner, DROP COLUMN remind_approvers;
ALTER TABLE expenses DROP COLUMN department_id;
ALTER TABLE reimbursements DROP COLUMN over_budget;
DROP TABLE budgets;
DROP INDEX purchase_orders_request_idx;
ALTER TABLE purchase_orders DROP COLUMN request_id, DROP COLUMN approved_total;
DROP TABLE purchase_request_lines;
DROP TABLE purchase_requests;
DELETE FROM approval_steps WHERE entity = 'purchase_request';
