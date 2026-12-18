-- +goose Up
-- Expenses, cash and bank, statement import and reconciliation (PRO-2002).

-- Expenses (EXP): spending that is not a stock purchase. Paid now from a
-- cash, bank or credit card account, or later (posted to accounts payable
-- with a due date and settled by expense payments).
CREATE TABLE expenses (
    id                  uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id         uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number              text          NOT NULL,
    date                date          NOT NULL,
    contact_id          uuid,
    pay_later           boolean       NOT NULL DEFAULT false,
    pay_from_account_id uuid,
    payment_method      text          NOT NULL DEFAULT '',
    due_date            date,
    payment_terms_days  integer       NOT NULL DEFAULT 0 CHECK (payment_terms_days >= 0),
    prices_include_tax  boolean       NOT NULL DEFAULT false,
    transaction_code    text          NOT NULL DEFAULT '',
    memo                text          NOT NULL DEFAULT '',
    subtotal            numeric(20,2) NOT NULL DEFAULT 0,
    dpp                 numeric(20,2) NOT NULL DEFAULT 0,
    ppn                 numeric(20,2) NOT NULL DEFAULT 0,
    total               numeric(20,2) NOT NULL DEFAULT 0,
    withholding         numeric(20,2) NOT NULL DEFAULT 0,
    amount_due          numeric(20,2) NOT NULL DEFAULT 0,
    amount_paid         numeric(20,2) NOT NULL DEFAULT 0,
    status              text          NOT NULL DEFAULT 'paid' CHECK (status IN ('paid','unpaid','partial','void')),
    recurring_id        uuid,
    created_by          uuid          REFERENCES users(id) ON DELETE SET NULL,
    voided_at           timestamptz,
    created_at          timestamptz   NOT NULL DEFAULT now(),
    updated_at          timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    CHECK (pay_later OR pay_from_account_id IS NOT NULL),
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, pay_from_account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX expenses_business_date_idx ON expenses (business_id, date DESC);
CREATE INDEX expenses_open_idx ON expenses (business_id, due_date) WHERE status IN ('unpaid','partial');

CREATE TABLE expense_lines (
    id             uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id    uuid          NOT NULL,
    expense_id     uuid          NOT NULL REFERENCES expenses(id) ON DELETE CASCADE,
    line_no        integer       NOT NULL,
    account_id     uuid          NOT NULL,
    description    text          NOT NULL DEFAULT '',
    amount         numeric(20,2) NOT NULL CHECK (amount >= 0),
    tax_ids        uuid[]        NOT NULL DEFAULT '{}',
    -- false: the PPN is not creditable and is added to the expense.
    ppn_creditable boolean       NOT NULL DEFAULT true,
    dpp            numeric(20,2) NOT NULL DEFAULT 0,
    ppn            numeric(20,2) NOT NULL DEFAULT 0,
    total          numeric(20,2) NOT NULL DEFAULT 0,
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX expense_lines_expense_idx ON expense_lines (expense_id);

-- PPh we withheld from the payee, one row per tax, for the withholding slip
-- (bukti potong) and a later e-Bupot export.
CREATE TABLE expense_withholdings (
    id           uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id  uuid          NOT NULL,
    expense_id   uuid          NOT NULL REFERENCES expenses(id) ON DELETE CASCADE,
    tax_id       uuid          NOT NULL,
    kind         text          NOT NULL,
    object_code  text          NOT NULL DEFAULT '',
    object_name  text          NOT NULL DEFAULT '',
    base         numeric(20,2) NOT NULL,
    rate         numeric(9,4)  NOT NULL,
    amount       numeric(20,2) NOT NULL,
    slip_number  text          NOT NULL DEFAULT '',
    slip_date    date,
    FOREIGN KEY (business_id, tax_id) REFERENCES taxes (business_id, id)
);
CREATE INDEX expense_withholdings_expense_idx ON expense_withholdings (expense_id);
CREATE INDEX expense_withholdings_business_idx ON expense_withholdings (business_id, kind);

-- Payments of pay-later expenses.
CREATE TABLE expense_payments (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number      text          NOT NULL,
    expense_id  uuid          NOT NULL,
    date        date          NOT NULL,
    account_id  uuid          NOT NULL,
    amount      numeric(20,2) NOT NULL CHECK (amount > 0),
    memo        text          NOT NULL DEFAULT '',
    voided_at   timestamptz,
    created_at  timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    FOREIGN KEY (business_id, expense_id) REFERENCES expenses (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX expense_payments_expense_idx ON expense_payments (expense_id);

-- Recurring expense templates. template is the expense request body.
CREATE TABLE expense_recurring (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id  uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    name         text        NOT NULL,
    template     jsonb       NOT NULL,
    day_of_month integer     NOT NULL CHECK (day_of_month BETWEEN 1 AND 31),
    next_run     date        NOT NULL,
    end_date     date,
    active       boolean     NOT NULL DEFAULT true,
    last_run_at  timestamptz,
    last_error   text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX expense_recurring_due_idx ON expense_recurring (next_run) WHERE active;

-- Transfers between cash and bank accounts (TRF), with an optional fee paid
-- from the source account.
CREATE TABLE bank_transfers (
    id              uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id     uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number          text          NOT NULL,
    date            date          NOT NULL,
    from_account_id uuid          NOT NULL,
    to_account_id   uuid          NOT NULL,
    amount          numeric(20,2) NOT NULL CHECK (amount > 0),
    fee             numeric(20,2) NOT NULL DEFAULT 0 CHECK (fee >= 0),
    fee_account_id  uuid,
    memo            text          NOT NULL DEFAULT '',
    voided_at       timestamptz,
    created_at      timestamptz   NOT NULL DEFAULT now(),
    updated_at      timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    CHECK (from_account_id <> to_account_id),
    FOREIGN KEY (business_id, from_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, to_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, fee_account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX bank_transfers_business_date_idx ON bank_transfers (business_id, date DESC);

-- Money received (BKM, kind receive) and money spent (BKK, kind spend) on a
-- cash or bank account, against any counter accounts.
CREATE TABLE bank_transactions (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    kind        text          NOT NULL CHECK (kind IN ('receive','spend')),
    number      text          NOT NULL,
    date        date          NOT NULL,
    account_id  uuid          NOT NULL,
    contact_id  uuid,
    memo        text          NOT NULL DEFAULT '',
    total       numeric(20,2) NOT NULL DEFAULT 0,
    voided_at   timestamptz,
    created_at  timestamptz   NOT NULL DEFAULT now(),
    updated_at  timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id)
);
CREATE INDEX bank_transactions_business_date_idx ON bank_transactions (business_id, date DESC);

CREATE TABLE bank_transaction_lines (
    id             uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id    uuid          NOT NULL,
    transaction_id uuid          NOT NULL REFERENCES bank_transactions(id) ON DELETE CASCADE,
    line_no        integer       NOT NULL,
    account_id     uuid          NOT NULL,
    description    text          NOT NULL DEFAULT '',
    amount         numeric(20,2) NOT NULL CHECK (amount > 0),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX bank_transaction_lines_tx_idx ON bank_transaction_lines (transaction_id);

-- Cheques and bilyet giro received, held until they clear.
CREATE TABLE giro_receivables (
    id                 uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id        uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    giro_number        text          NOT NULL,
    bank_name          text          NOT NULL DEFAULT '',
    contact_id         uuid,
    amount             numeric(20,2) NOT NULL CHECK (amount > 0),
    received_date      date          NOT NULL,
    due_date           date          NOT NULL,
    counter_account_id uuid          NOT NULL,
    status             text          NOT NULL DEFAULT 'held' CHECK (status IN ('held','cleared','bounced','void')),
    deposit_account_id uuid,
    cleared_date       date,
    memo               text          NOT NULL DEFAULT '',
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now(),
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, counter_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, deposit_account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX giro_receivables_business_idx ON giro_receivables (business_id, status, due_date);

-- Bank statement imports and their lines.
CREATE TABLE bank_statement_imports (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id    uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    account_id     uuid        NOT NULL,
    attachment_id  uuid        REFERENCES attachments(id) ON DELETE SET NULL,
    file_name      text        NOT NULL DEFAULT '',
    format         text        NOT NULL,
    rows_read      integer     NOT NULL DEFAULT 0,
    rows_imported  integer     NOT NULL DEFAULT 0,
    rows_duplicate integer     NOT NULL DEFAULT 0,
    created_by     uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);

CREATE TABLE bank_statement_lines (
    id                  uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id         uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    account_id          uuid          NOT NULL,
    import_id           uuid          REFERENCES bank_statement_imports(id) ON DELETE SET NULL,
    date                date          NOT NULL,
    description         text          NOT NULL DEFAULT '',
    reference           text          NOT NULL DEFAULT '',
    amount              numeric(20,2) NOT NULL,  -- money in positive, money out negative
    balance             numeric(20,2),
    hash                text          NOT NULL,
    status              text          NOT NULL DEFAULT 'unmatched' CHECK (status IN ('unmatched','matched','ignored','created')),
    created_source_type text          NOT NULL DEFAULT '',
    created_source_id   uuid,
    created_at          timestamptz   NOT NULL DEFAULT now(),
    updated_at          timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, account_id, hash),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX bank_statement_lines_account_idx ON bank_statement_lines (business_id, account_id, date);
CREATE INDEX bank_statement_lines_unmatched_idx ON bank_statement_lines (business_id, account_id) WHERE status = 'unmatched';

-- Statement line <-> journal line links. journal_lines are immutable, so
-- reconciliation state lives here. One statement line may match several
-- journal lines and several statement lines may match one journal line.
CREATE TABLE bank_statement_matches (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id       uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    statement_line_id uuid        NOT NULL REFERENCES bank_statement_lines(id) ON DELETE CASCADE,
    journal_line_id   uuid        NOT NULL REFERENCES journal_lines(id),
    created_by        uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (statement_line_id, journal_line_id)
);
CREATE INDEX bank_statement_matches_journal_idx ON bank_statement_matches (journal_line_id);

-- Matching rules: description contains text -> account, contact.
CREATE TABLE bank_rules (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id       uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    name              text        NOT NULL,
    bank_account_id   uuid,
    contains          text        NOT NULL,
    direction         text        NOT NULL DEFAULT 'any' CHECK (direction IN ('any','in','out')),
    target_account_id uuid        NOT NULL,
    contact_id        uuid,
    priority          integer     NOT NULL DEFAULT 100,
    active            boolean     NOT NULL DEFAULT true,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (business_id, bank_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, target_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id)
);

-- Reconciliation sessions per bank account: the statement end date and
-- balance, and the journal lines ticked as cleared.
CREATE TABLE bank_reconciliations (
    id                    uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id           uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    account_id            uuid          NOT NULL,
    statement_end_date    date          NOT NULL,
    statement_end_balance numeric(20,2) NOT NULL,
    status                text          NOT NULL DEFAULT 'open' CHECK (status IN ('open','completed')),
    cleared_balance       numeric(20,2) NOT NULL DEFAULT 0,
    difference            numeric(20,2) NOT NULL DEFAULT 0,
    completed_at          timestamptz,
    created_by            uuid          REFERENCES users(id) ON DELETE SET NULL,
    created_at            timestamptz   NOT NULL DEFAULT now(),
    updated_at            timestamptz   NOT NULL DEFAULT now(),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX bank_reconciliations_account_idx ON bank_reconciliations (business_id, account_id, statement_end_date);
CREATE UNIQUE INDEX bank_reconciliations_one_open ON bank_reconciliations (business_id, account_id) WHERE status = 'open';

CREATE TABLE bank_reconciliation_lines (
    reconciliation_id uuid NOT NULL REFERENCES bank_reconciliations(id) ON DELETE CASCADE,
    business_id       uuid NOT NULL,
    journal_line_id   uuid NOT NULL REFERENCES journal_lines(id),
    PRIMARY KEY (reconciliation_id, journal_line_id),
    UNIQUE (journal_line_id)
);

-- "Perlu tindakan": per-business snooze and dismiss state of action keys.
CREATE TABLE action_states (
    business_id   uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    key           text        NOT NULL,
    snoozed_until date,
    dismissed_at  timestamptz,
    updated_by    uuid        REFERENCES users(id) ON DELETE SET NULL,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (business_id, key)
);

-- +goose Down
DROP TABLE action_states;
DROP TABLE bank_reconciliation_lines;
DROP TABLE bank_reconciliations;
DROP TABLE bank_rules;
DROP TABLE bank_statement_matches;
DROP TABLE bank_statement_lines;
DROP TABLE bank_statement_imports;
DROP TABLE giro_receivables;
DROP TABLE bank_transaction_lines;
DROP TABLE bank_transactions;
DROP TABLE bank_transfers;
DROP TABLE expense_recurring;
DROP TABLE expense_payments;
DROP TABLE expense_withholdings;
DROP TABLE expense_lines;
DROP TABLE expenses;
