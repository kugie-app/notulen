-- +goose Up
-- Employee reimbursements and the approval steps they share with purchase
-- requests (PRO-2026). The "employee" role only submits its own requests.
ALTER TABLE memberships DROP CONSTRAINT memberships_role_check;
ALTER TABLE memberships ADD CONSTRAINT memberships_role_check CHECK (role IN ('owner','admin','accountant','staff','viewer','employee'));
ALTER TABLE invites DROP CONSTRAINT invites_role_check;
ALTER TABLE invites ADD CONSTRAINT invites_role_check CHECK (role IN ('admin','accountant','staff','viewer','employee'));

CREATE TABLE departments (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id  uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    name         text        NOT NULL,
    head_user_id uuid        REFERENCES users(id) ON DELETE SET NULL,
    archived_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, id)
);
CREATE UNIQUE INDEX departments_name_idx ON departments (business_id, lower(name)) WHERE archived_at IS NULL;

-- Where a member works and where their reimbursements are paid to.
ALTER TABLE memberships
    ADD COLUMN department_id       uuid REFERENCES departments(id) ON DELETE SET NULL,
    ADD COLUMN payout_bank         text NOT NULL DEFAULT '',
    ADD COLUMN payout_account      text NOT NULL DEFAULT '',
    ADD COLUMN payout_account_name text NOT NULL DEFAULT '';

-- Plain names employees pick; each posts to an account.
CREATE TABLE expense_categories (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    name        text        NOT NULL,
    account_id  uuid        NOT NULL,
    position    integer     NOT NULL DEFAULT 0,
    archived_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE UNIQUE INDEX expense_categories_name_idx ON expense_categories (business_id, lower(name)) WHERE archived_at IS NULL;

-- One row per business that changed the defaults (see package approvals).
CREATE TABLE approval_settings (
    business_id           uuid          PRIMARY KEY REFERENCES businesses(id) ON DELETE CASCADE,
    reimbursement_tiers   jsonb         NOT NULL,
    receipt_required_over numeric(20,2) NOT NULL DEFAULT 50000,
    updated_at            timestamptz   NOT NULL DEFAULT now()
);

-- The approvals a document needs. A resubmitted document starts a new round,
-- so earlier decisions stay as history. One step per document is 'waiting'.
CREATE TABLE approval_steps (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id   uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    entity        text        NOT NULL,
    entity_id     uuid        NOT NULL,
    round         integer     NOT NULL,
    position      integer     NOT NULL,
    kind          text        NOT NULL CHECK (kind IN ('head','finance','owner')),
    department_id uuid        REFERENCES departments(id) ON DELETE SET NULL,
    submitted_by  uuid        REFERENCES users(id) ON DELETE SET NULL,
    status        text        NOT NULL CHECK (status IN ('pending','waiting','approved','returned','rejected','cancelled')),
    decided_by    uuid        REFERENCES users(id) ON DELETE SET NULL,
    decided_at    timestamptz,
    note          text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, entity, entity_id, round, position)
);
CREATE UNIQUE INDEX approval_steps_waiting_idx ON approval_steps (business_id, entity, entity_id) WHERE status = 'waiting';

-- Who may decide each waiting step. The submitter never may. When the
-- department has no head, or the business has nobody in finance, the step
-- falls to the owners. Members only: someone who left drops out by itself.
CREATE VIEW approval_waiting AS
SELECT s.id AS step_id, s.business_id, s.entity, s.entity_id, u.id AS user_id, u.name, u.email::text AS email, u.locale
FROM approval_steps s
JOIN memberships m ON m.business_id = s.business_id
JOIN users u ON u.id = m.user_id
LEFT JOIN departments d ON d.id = s.department_id
WHERE s.status = 'waiting'
  AND u.id IS DISTINCT FROM s.submitted_by
  AND CASE s.kind
        WHEN 'owner' THEN m.role = 'owner'
        WHEN 'head' THEN u.id = d.head_user_id OR (m.role = 'owner' AND NOT EXISTS (
            SELECT 1 FROM memberships h WHERE h.business_id = s.business_id AND h.user_id = d.head_user_id AND h.user_id IS DISTINCT FROM s.submitted_by))
        ELSE m.role IN ('accountant','admin') OR (m.role = 'owner' AND NOT EXISTS (
            SELECT 1 FROM memberships f WHERE f.business_id = s.business_id AND f.role IN ('accountant','admin') AND f.user_id IS DISTINCT FROM s.submitted_by))
      END;

-- One payment covers any number of one person's reimbursements, so it matches
-- one line of the bank statement.
CREATE TABLE reimbursement_payments (
    id              uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id     uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number          text          NOT NULL,
    date            date          NOT NULL,
    user_id         uuid          REFERENCES users(id) ON DELETE SET NULL,
    account_id      uuid          NOT NULL,
    amount          numeric(20,2) NOT NULL CHECK (amount > 0),
    -- the account the money went to, as it was on the day
    payout_bank     text          NOT NULL DEFAULT '',
    payout_account  text          NOT NULL DEFAULT '',
    voided_at       timestamptz,
    created_at      timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);

CREATE TABLE reimbursements (
    id            uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id   uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number        text          NOT NULL DEFAULT '', -- given on first submission
    user_id       uuid          REFERENCES users(id) ON DELETE SET NULL,
    department_id uuid,
    title         text          NOT NULL DEFAULT '',
    status        text          NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','waiting','returned','rejected','approved','paid')),
    total         numeric(20,2) NOT NULL DEFAULT 0,
    submitted_at  timestamptz,
    approved_on   date,         -- the journal's date
    payment_id    uuid,
    created_at    timestamptz   NOT NULL DEFAULT now(),
    updated_at    timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, department_id) REFERENCES departments (business_id, id),
    FOREIGN KEY (business_id, payment_id) REFERENCES reimbursement_payments (business_id, id)
);
CREATE UNIQUE INDEX reimbursements_number_idx ON reimbursements (business_id, number) WHERE number <> '';
CREATE INDEX reimbursements_user_idx ON reimbursements (business_id, user_id, created_at DESC);
CREATE INDEX reimbursements_status_idx ON reimbursements (business_id, status);

-- One receipt per line.
CREATE TABLE reimbursement_lines (
    id                uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id       uuid          NOT NULL,
    reimbursement_id  uuid          NOT NULL,
    line_no           integer       NOT NULL,
    date              date,
    category_id       uuid,
    account_id        uuid,         -- set when submitted; finance may change it
    description       text          NOT NULL DEFAULT '',
    amount            numeric(20,2) NOT NULL DEFAULT 0 CHECK (amount >= 0),
    attachment_id     uuid          REFERENCES attachments(id) ON DELETE SET NULL,
    no_receipt_reason text          NOT NULL DEFAULT '',
    FOREIGN KEY (business_id, reimbursement_id) REFERENCES reimbursements (business_id, id) ON DELETE CASCADE,
    FOREIGN KEY (business_id, category_id) REFERENCES expense_categories (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX reimbursement_lines_doc_idx ON reimbursement_lines (reimbursement_id, line_no);
CREATE INDEX reimbursement_lines_attachment_idx ON reimbursement_lines (attachment_id);

-- Finds the same receipt sent twice.
ALTER TABLE attachments ADD COLUMN sha256 text NOT NULL DEFAULT '';
CREATE INDEX attachments_sha256_idx ON attachments (business_id, sha256) WHERE sha256 <> '';

-- +goose Down
DROP INDEX attachments_sha256_idx;
ALTER TABLE attachments DROP COLUMN sha256;
DROP TABLE reimbursement_lines;
DROP TABLE reimbursements;
DROP TABLE reimbursement_payments;
DROP VIEW approval_waiting;
DROP TABLE approval_steps;
DROP TABLE approval_settings;
DROP TABLE expense_categories;
ALTER TABLE memberships DROP COLUMN department_id, DROP COLUMN payout_bank, DROP COLUMN payout_account, DROP COLUMN payout_account_name;
DROP TABLE departments;
UPDATE memberships SET role = 'viewer', permissions = NULL WHERE role = 'employee';
DELETE FROM invites WHERE role = 'employee';
ALTER TABLE invites DROP CONSTRAINT invites_role_check;
ALTER TABLE invites ADD CONSTRAINT invites_role_check CHECK (role IN ('admin','accountant','staff','viewer'));
ALTER TABLE memberships DROP CONSTRAINT memberships_role_check;
ALTER TABLE memberships ADD CONSTRAINT memberships_role_check CHECK (role IN ('owner','admin','accountant','staff','viewer'));
