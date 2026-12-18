-- +goose Up
-- Chart of accounts. category is one of the 17 account categories found in
-- Indonesian SME bookkeeping; each category also has a short four-letter type
-- code (ledger.TypeCode) used when importing and exporting account lists.
CREATE TABLE accounts (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id    uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    code           text        NOT NULL,
    name           text        NOT NULL,
    name_en        text        NOT NULL DEFAULT '',
    category       text        NOT NULL CHECK (category IN (
                       'cash_bank','receivable','inventory','other_current_asset','fixed_asset',
                       'depreciation','other_asset','payable','credit_card','other_current_liability',
                       'long_term_liability','equity','revenue','other_income','cogs','expense','other_expense')),
    parent_id      uuid        REFERENCES accounts(id) ON DELETE RESTRICT,
    is_header      boolean     NOT NULL DEFAULT false,
    description    text        NOT NULL DEFAULT '',
    bank_name      text        NOT NULL DEFAULT '',
    bank_account_number text   NOT NULL DEFAULT '',
    bank_account_holder text   NOT NULL DEFAULT '',
    is_archived    boolean     NOT NULL DEFAULT false,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, code),
    UNIQUE (business_id, id)
);
CREATE INDEX accounts_business_idx ON accounts (business_id, category);

-- Which account each kind of automatic posting uses (sales revenue, PPN
-- keluaran, AR, ...). used_at is set on first posting; after that the
-- mapping can only change when no open documents depend on it.
CREATE TABLE account_mappings (
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    key         text        NOT NULL,
    account_id  uuid        NOT NULL,
    used_at     timestamptz,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (business_id, key),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);

CREATE TABLE journal_entries (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id  uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number       text        NOT NULL,
    date         date        NOT NULL,
    source_type  text        NOT NULL DEFAULT 'manual',
    source_id    uuid,
    source_number text       NOT NULL DEFAULT '',
    memo         text        NOT NULL DEFAULT '',
    reversal_of  uuid        REFERENCES journal_entries(id),
    reversed_by  uuid        REFERENCES journal_entries(id),
    created_by   uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, number)
);
CREATE INDEX journal_entries_business_date_idx ON journal_entries (business_id, date);
CREATE INDEX journal_entries_source_idx ON journal_entries (business_id, source_type, source_id);

CREATE TABLE journal_lines (
    id           uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    entry_id     uuid          NOT NULL REFERENCES journal_entries(id) ON DELETE CASCADE,
    business_id  uuid          NOT NULL,
    line_no      integer       NOT NULL,
    account_id   uuid          NOT NULL,
    debit        numeric(20,2) NOT NULL DEFAULT 0 CHECK (debit  >= 0),
    credit       numeric(20,2) NOT NULL DEFAULT 0 CHECK (credit >= 0),
    contact_id   uuid,
    description  text          NOT NULL DEFAULT '',
    CHECK (debit = 0 OR credit = 0),
    CHECK (debit <> 0 OR credit <> 0),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX journal_lines_entry_idx   ON journal_lines (entry_id);
CREATE INDEX journal_lines_account_idx ON journal_lines (business_id, account_id);
CREATE INDEX journal_lines_contact_idx ON journal_lines (business_id, contact_id) WHERE contact_id IS NOT NULL;

-- Every entry must balance. Checked at commit so lines can be inserted one by one.
-- +goose StatementBegin
CREATE FUNCTION journal_entry_balanced() RETURNS trigger AS $$
DECLARE
    eid uuid := COALESCE(NEW.entry_id, OLD.entry_id);
    d numeric; c numeric; n integer;
BEGIN
    SELECT COALESCE(sum(debit),0), COALESCE(sum(credit),0), count(*) INTO d, c, n
    FROM journal_lines WHERE entry_id = eid;
    IF n > 0 AND d <> c THEN
        RAISE EXCEPTION 'journal entry % is not balanced: debit % credit %', eid, d, c;
    END IF;
    IF n = 0 AND EXISTS (SELECT 1 FROM journal_entries WHERE id = eid) THEN
        RAISE EXCEPTION 'journal entry % has no lines', eid;
    END IF;
    RETURN NULL;
END $$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER journal_lines_balanced
    AFTER INSERT OR UPDATE OR DELETE ON journal_lines
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION journal_entry_balanced();

-- Posted lines are immutable. Corrections are reversals.
-- +goose StatementBegin
CREATE FUNCTION journal_lines_immutable() RETURNS trigger AS $$
BEGIN
    IF current_setting('notulen.allow_ledger_delete', true) = 'on' THEN
        RETURN COALESCE(NEW, OLD);
    END IF;
    RAISE EXCEPTION 'posted journal lines cannot be changed; reverse the entry instead';
END $$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER journal_lines_no_update BEFORE UPDATE OR DELETE ON journal_lines
    FOR EACH ROW EXECUTE FUNCTION journal_lines_immutable();

-- Year-end close: each closed fiscal year records its closing entry.
CREATE TABLE fiscal_year_closes (
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    year_end    date        NOT NULL,
    entry_id    uuid        REFERENCES journal_entries(id),
    closed_by   uuid        REFERENCES users(id) ON DELETE SET NULL,
    closed_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (business_id, year_end)
);

-- +goose Down
DROP TABLE fiscal_year_closes;
DROP TRIGGER journal_lines_no_update ON journal_lines;
DROP FUNCTION journal_lines_immutable();
DROP TRIGGER journal_lines_balanced ON journal_lines;
DROP FUNCTION journal_entry_balanced();
DROP TABLE journal_lines;
DROP TABLE journal_entries;
DROP TABLE account_mappings;
DROP TABLE accounts;
