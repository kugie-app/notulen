-- +goose Up
-- Sales (PRO-2000, PRO-1994): quote -> order -> delivery -> invoice ->
-- payment, plus down payments, returns, withholding received, public invoice
-- links and "already paid" claims. Every line table has the same shape so
-- one piece of code computes and stores lines for every document. Line links
-- (quote_line_id, order_line_id, delivery_line_id, invoice_line_id) record
-- where a line was converted from; remaining quantities are computed from them.

CREATE TABLE sales_quotes (
    id                 uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id        uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number             text          NOT NULL,
    date               date          NOT NULL,
    expiry_date        date,
    state              text          NOT NULL DEFAULT 'open' CHECK (state IN ('open','accepted','declined','void')),
    contact_id         uuid          NOT NULL,
    reference          text          NOT NULL DEFAULT '',
    notes              text          NOT NULL DEFAULT '',
    terms              text          NOT NULL DEFAULT '',
    salesperson_id     uuid          REFERENCES users(id) ON DELETE SET NULL,
    warehouse_id       uuid,
    prices_include_tax boolean       NOT NULL DEFAULT false,
    transaction_type   text          NOT NULL DEFAULT 'CTAS_INVOICE',
    transaction_code   text          NOT NULL DEFAULT '04' CHECK (transaction_code ~ '^(0[1-9]|10)$'),
    discount_percent   numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount    numeric(20,2) NOT NULL DEFAULT 0,
    subtotal           numeric(20,2) NOT NULL DEFAULT 0,
    discount_total     numeric(20,2) NOT NULL DEFAULT 0,
    dpp                numeric(20,2) NOT NULL DEFAULT 0,
    other_dpp          numeric(20,2) NOT NULL DEFAULT 0,
    ppn                numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm              numeric(20,2) NOT NULL DEFAULT 0,
    total              numeric(20,2) NOT NULL DEFAULT 0,
    withholding        numeric(20,2) NOT NULL DEFAULT 0,
    amount_due         numeric(20,2) NOT NULL DEFAULT 0,
    taxes              jsonb         NOT NULL DEFAULT '[]'::jsonb,
    created_by         uuid          REFERENCES users(id) ON DELETE SET NULL,
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX sales_quotes_list_idx ON sales_quotes (business_id, date DESC);
CREATE TABLE sales_quote_lines (
    id               uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id      uuid          NOT NULL,
    doc_id           uuid          NOT NULL REFERENCES sales_quotes(id) ON DELETE CASCADE,
    line_no          integer       NOT NULL,
    item_id          uuid,
    description      text          NOT NULL DEFAULT '',
    qty              numeric(20,4) NOT NULL CHECK (qty >= 0),
    unit_id          uuid,
    base_qty         numeric(20,4) NOT NULL DEFAULT 0,
    unit_price       numeric(20,2) NOT NULL DEFAULT 0 CHECK (unit_price >= 0),
    discount_percent numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount  numeric(20,2) NOT NULL DEFAULT 0,
    tax_ids          uuid[]        NOT NULL DEFAULT '{}',
    tax_group_id     uuid,
    account_id       uuid,
    warehouse_id     uuid,
    gross            numeric(20,2) NOT NULL DEFAULT 0,
    line_discount    numeric(20,2) NOT NULL DEFAULT 0,
    doc_discount     numeric(20,2) NOT NULL DEFAULT 0,
    net              numeric(20,2) NOT NULL DEFAULT 0,
    dpp              numeric(20,2) NOT NULL DEFAULT 0,
    other_dpp        numeric(20,2) NOT NULL DEFAULT 0,
    ppn              numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm            numeric(20,2) NOT NULL DEFAULT 0,
    total            numeric(20,2) NOT NULL DEFAULT 0,
    taxes            jsonb         NOT NULL DEFAULT '[]'::jsonb,
    cost             numeric(20,2) NOT NULL DEFAULT 0,
    quote_line_id    uuid,
    order_line_id    uuid,
    delivery_line_id uuid,
    invoice_line_id  uuid,
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id),
    FOREIGN KEY (business_id, unit_id) REFERENCES units (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX sales_quote_lines_doc_idx ON sales_quote_lines (doc_id, line_no);

CREATE TABLE sales_orders (
    id                 uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id        uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number             text          NOT NULL,
    date               date          NOT NULL,
    expected_date      date,
    quote_id           uuid          REFERENCES sales_quotes(id),
    state              text          NOT NULL DEFAULT 'open' CHECK (state IN ('open','closed','void')),
    contact_id         uuid          NOT NULL,
    reference          text          NOT NULL DEFAULT '',
    notes              text          NOT NULL DEFAULT '',
    terms              text          NOT NULL DEFAULT '',
    salesperson_id     uuid          REFERENCES users(id) ON DELETE SET NULL,
    warehouse_id       uuid,
    prices_include_tax boolean       NOT NULL DEFAULT false,
    transaction_type   text          NOT NULL DEFAULT 'CTAS_INVOICE',
    transaction_code   text          NOT NULL DEFAULT '04' CHECK (transaction_code ~ '^(0[1-9]|10)$'),
    discount_percent   numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount    numeric(20,2) NOT NULL DEFAULT 0,
    subtotal           numeric(20,2) NOT NULL DEFAULT 0,
    discount_total     numeric(20,2) NOT NULL DEFAULT 0,
    dpp                numeric(20,2) NOT NULL DEFAULT 0,
    other_dpp          numeric(20,2) NOT NULL DEFAULT 0,
    ppn                numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm              numeric(20,2) NOT NULL DEFAULT 0,
    total              numeric(20,2) NOT NULL DEFAULT 0,
    withholding        numeric(20,2) NOT NULL DEFAULT 0,
    amount_due         numeric(20,2) NOT NULL DEFAULT 0,
    taxes              jsonb         NOT NULL DEFAULT '[]'::jsonb,
    created_by         uuid          REFERENCES users(id) ON DELETE SET NULL,
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX sales_orders_list_idx ON sales_orders (business_id, date DESC);
CREATE TABLE sales_order_lines (
    id               uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id      uuid          NOT NULL,
    doc_id           uuid          NOT NULL REFERENCES sales_orders(id) ON DELETE CASCADE,
    line_no          integer       NOT NULL,
    item_id          uuid,
    description      text          NOT NULL DEFAULT '',
    qty              numeric(20,4) NOT NULL CHECK (qty >= 0),
    unit_id          uuid,
    base_qty         numeric(20,4) NOT NULL DEFAULT 0,
    unit_price       numeric(20,2) NOT NULL DEFAULT 0 CHECK (unit_price >= 0),
    discount_percent numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount  numeric(20,2) NOT NULL DEFAULT 0,
    tax_ids          uuid[]        NOT NULL DEFAULT '{}',
    tax_group_id     uuid,
    account_id       uuid,
    warehouse_id     uuid,
    gross            numeric(20,2) NOT NULL DEFAULT 0,
    line_discount    numeric(20,2) NOT NULL DEFAULT 0,
    doc_discount     numeric(20,2) NOT NULL DEFAULT 0,
    net              numeric(20,2) NOT NULL DEFAULT 0,
    dpp              numeric(20,2) NOT NULL DEFAULT 0,
    other_dpp        numeric(20,2) NOT NULL DEFAULT 0,
    ppn              numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm            numeric(20,2) NOT NULL DEFAULT 0,
    total            numeric(20,2) NOT NULL DEFAULT 0,
    taxes            jsonb         NOT NULL DEFAULT '[]'::jsonb,
    cost             numeric(20,2) NOT NULL DEFAULT 0,
    quote_line_id    uuid,
    order_line_id    uuid,
    delivery_line_id uuid,
    invoice_line_id  uuid,
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id),
    FOREIGN KEY (business_id, unit_id) REFERENCES units (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX sales_order_lines_doc_idx ON sales_order_lines (doc_id, line_no);

-- Delivery note (surat jalan). Issues stock and posts COGS when saved.
CREATE TABLE deliveries (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id      uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number           text        NOT NULL,
    date             date        NOT NULL,
    contact_id       uuid        NOT NULL,
    order_id         uuid        REFERENCES sales_orders(id),
    warehouse_id     uuid,
    reference        text        NOT NULL DEFAULT '',
    notes            text        NOT NULL DEFAULT '',
    shipping_address text        NOT NULL DEFAULT '',
    carrier          text        NOT NULL DEFAULT '',
    tracking_number  text        NOT NULL DEFAULT '',
    state            text        NOT NULL DEFAULT 'posted' CHECK (state IN ('posted','void')),
    created_by       uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX deliveries_list_idx ON deliveries (business_id, date DESC);
CREATE TABLE delivery_lines (
    id               uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id      uuid          NOT NULL,
    doc_id           uuid          NOT NULL REFERENCES deliveries(id) ON DELETE CASCADE,
    line_no          integer       NOT NULL,
    item_id          uuid,
    description      text          NOT NULL DEFAULT '',
    qty              numeric(20,4) NOT NULL CHECK (qty >= 0),
    unit_id          uuid,
    base_qty         numeric(20,4) NOT NULL DEFAULT 0,
    unit_price       numeric(20,2) NOT NULL DEFAULT 0 CHECK (unit_price >= 0),
    discount_percent numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount  numeric(20,2) NOT NULL DEFAULT 0,
    tax_ids          uuid[]        NOT NULL DEFAULT '{}',
    tax_group_id     uuid,
    account_id       uuid,
    warehouse_id     uuid,
    gross            numeric(20,2) NOT NULL DEFAULT 0,
    line_discount    numeric(20,2) NOT NULL DEFAULT 0,
    doc_discount     numeric(20,2) NOT NULL DEFAULT 0,
    net              numeric(20,2) NOT NULL DEFAULT 0,
    dpp              numeric(20,2) NOT NULL DEFAULT 0,
    other_dpp        numeric(20,2) NOT NULL DEFAULT 0,
    ppn              numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm            numeric(20,2) NOT NULL DEFAULT 0,
    total            numeric(20,2) NOT NULL DEFAULT 0,
    taxes            jsonb         NOT NULL DEFAULT '[]'::jsonb,
    cost             numeric(20,2) NOT NULL DEFAULT 0,
    quote_line_id    uuid,
    order_line_id    uuid,
    delivery_line_id uuid,
    invoice_line_id  uuid,
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id),
    FOREIGN KEY (business_id, unit_id) REFERENCES units (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX delivery_lines_doc_idx ON delivery_lines (doc_id, line_no);

-- Sales invoice. paid_amount is everything that has reduced its receivable
-- (payments incl. withholding, applied down payments, credit notes); it is
-- recomputed from sales_invoice_credits whenever one of those changes.
CREATE TABLE sales_invoices (
    id                  uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id         uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number              text          NOT NULL,
    date                date          NOT NULL,
    due_date            date          NOT NULL,
    payment_terms_days  integer       NOT NULL DEFAULT 0,
    order_id            uuid          REFERENCES sales_orders(id),
    delivery_id         uuid          REFERENCES deliveries(id),
    state               text          NOT NULL DEFAULT 'posted' CHECK (state IN ('draft','posted','void')),
    paid_amount         numeric(20,2) NOT NULL DEFAULT 0,
    -- Tax invoice (faktur pajak) fields for the Coretax export (PRO-1994).
    faktur_number       text          NOT NULL DEFAULT '',
    faktur_date         date,
    faktur_status       text          NOT NULL DEFAULT 'none'
                            CHECK (faktur_status IN ('none','draft','uploaded','approved','replaced','cancelled')),
    replaces_invoice_id uuid          REFERENCES sales_invoices(id),
    -- Buyer tax identity as it was when the invoice was saved.
    buyer_name          text          NOT NULL DEFAULT '',
    buyer_tax_id_type   text          NOT NULL DEFAULT '',
    buyer_tax_id_number text          NOT NULL DEFAULT '',
    buyer_nitku         text          NOT NULL DEFAULT '',
    buyer_address       text          NOT NULL DEFAULT '',
    buyer_email         text          NOT NULL DEFAULT '',
    -- Public link (long random token) and when the customer first opened it.
    share_token         text          UNIQUE,
    first_viewed_at     timestamptz,
    last_viewed_at      timestamptz,
    last_sent_at        timestamptz,
    last_reminded_at    timestamptz,
    contact_id         uuid          NOT NULL,
    reference          text          NOT NULL DEFAULT '',
    notes              text          NOT NULL DEFAULT '',
    terms              text          NOT NULL DEFAULT '',
    salesperson_id     uuid          REFERENCES users(id) ON DELETE SET NULL,
    warehouse_id       uuid,
    prices_include_tax boolean       NOT NULL DEFAULT false,
    transaction_type   text          NOT NULL DEFAULT 'CTAS_INVOICE',
    transaction_code   text          NOT NULL DEFAULT '04' CHECK (transaction_code ~ '^(0[1-9]|10)$'),
    discount_percent   numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount    numeric(20,2) NOT NULL DEFAULT 0,
    subtotal           numeric(20,2) NOT NULL DEFAULT 0,
    discount_total     numeric(20,2) NOT NULL DEFAULT 0,
    dpp                numeric(20,2) NOT NULL DEFAULT 0,
    other_dpp          numeric(20,2) NOT NULL DEFAULT 0,
    ppn                numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm              numeric(20,2) NOT NULL DEFAULT 0,
    total              numeric(20,2) NOT NULL DEFAULT 0,
    withholding        numeric(20,2) NOT NULL DEFAULT 0,
    amount_due         numeric(20,2) NOT NULL DEFAULT 0,
    taxes              jsonb         NOT NULL DEFAULT '[]'::jsonb,
    created_by         uuid          REFERENCES users(id) ON DELETE SET NULL,
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX sales_invoices_list_idx ON sales_invoices (business_id, date DESC);
CREATE INDEX sales_invoices_contact_idx ON sales_invoices (business_id, contact_id, due_date);
CREATE TABLE sales_invoice_lines (
    id               uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id      uuid          NOT NULL,
    doc_id           uuid          NOT NULL REFERENCES sales_invoices(id) ON DELETE CASCADE,
    line_no          integer       NOT NULL,
    item_id          uuid,
    description      text          NOT NULL DEFAULT '',
    qty              numeric(20,4) NOT NULL CHECK (qty >= 0),
    unit_id          uuid,
    base_qty         numeric(20,4) NOT NULL DEFAULT 0,
    unit_price       numeric(20,2) NOT NULL DEFAULT 0 CHECK (unit_price >= 0),
    discount_percent numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount  numeric(20,2) NOT NULL DEFAULT 0,
    tax_ids          uuid[]        NOT NULL DEFAULT '{}',
    tax_group_id     uuid,
    account_id       uuid,
    warehouse_id     uuid,
    gross            numeric(20,2) NOT NULL DEFAULT 0,
    line_discount    numeric(20,2) NOT NULL DEFAULT 0,
    doc_discount     numeric(20,2) NOT NULL DEFAULT 0,
    net              numeric(20,2) NOT NULL DEFAULT 0,
    dpp              numeric(20,2) NOT NULL DEFAULT 0,
    other_dpp        numeric(20,2) NOT NULL DEFAULT 0,
    ppn              numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm            numeric(20,2) NOT NULL DEFAULT 0,
    total            numeric(20,2) NOT NULL DEFAULT 0,
    taxes            jsonb         NOT NULL DEFAULT '[]'::jsonb,
    cost             numeric(20,2) NOT NULL DEFAULT 0,
    quote_line_id    uuid,
    order_line_id    uuid,
    delivery_line_id uuid,
    invoice_line_id  uuid,
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id),
    FOREIGN KEY (business_id, unit_id) REFERENCES units (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX sales_invoice_lines_doc_idx ON sales_invoice_lines (doc_id, line_no);

-- Customer payment (penerimaan): one customer, many invoices.
CREATE TABLE sales_payments (
    id              uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id     uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number          text          NOT NULL,
    date            date          NOT NULL,
    contact_id      uuid          NOT NULL,
    account_id      uuid          NOT NULL,
    payment_method  text          NOT NULL DEFAULT 'bank_transfer'
                        CHECK (payment_method IN ('cash','bank_transfer','cheque','giro','qris','virtual_account','ewallet','debit_card','credit_card','edc','other')),
    amount          numeric(20,2) NOT NULL CHECK (amount >= 0), -- cash received
    applied         numeric(20,2) NOT NULL DEFAULT 0,           -- receivable cleared
    withholding     numeric(20,2) NOT NULL DEFAULT 0,
    bank_charges    numeric(20,2) NOT NULL DEFAULT 0 CHECK (bank_charges >= 0),
    overpayment     numeric(20,2) NOT NULL DEFAULT 0 CHECK (overpayment >= 0),
    reference       text          NOT NULL DEFAULT '',
    notes           text          NOT NULL DEFAULT '',
    state           text          NOT NULL DEFAULT 'posted' CHECK (state IN ('posted','void')),
    created_by      uuid          REFERENCES users(id) ON DELETE SET NULL,
    created_at      timestamptz   NOT NULL DEFAULT now(),
    updated_at      timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX sales_payments_list_idx ON sales_payments (business_id, date DESC);

-- amount is the receivable cleared on the invoice: cash plus PPh withheld.
CREATE TABLE sales_payment_lines (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid          NOT NULL,
    payment_id  uuid          NOT NULL REFERENCES sales_payments(id) ON DELETE CASCADE,
    invoice_id  uuid          NOT NULL REFERENCES sales_invoices(id),
    amount      numeric(20,2) NOT NULL CHECK (amount > 0),
    withholding numeric(20,2) NOT NULL DEFAULT 0
);
CREATE INDEX sales_payment_lines_invoice_idx ON sales_payment_lines (invoice_id);

-- PPh withheld by the customer (our prepaid tax), with the withholding slip
-- (bukti potong) the customer gives us.
CREATE TABLE sales_withholdings (
    id              uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id     uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    payment_id      uuid          NOT NULL REFERENCES sales_payments(id) ON DELETE CASCADE,
    payment_line_id uuid          NOT NULL REFERENCES sales_payment_lines(id) ON DELETE CASCADE,
    invoice_id      uuid          NOT NULL REFERENCES sales_invoices(id),
    tax_id          uuid,
    kind            text          NOT NULL CHECK (kind IN ('PPH22','PPH23','PPH4_2')),
    rate            numeric(9,4)  NOT NULL DEFAULT 0,
    base            numeric(20,2) NOT NULL DEFAULT 0,
    amount          numeric(20,2) NOT NULL CHECK (amount > 0),
    account_id      uuid          NOT NULL,
    slip_number     text          NOT NULL DEFAULT '',
    slip_date       date,
    FOREIGN KEY (business_id, tax_id) REFERENCES taxes (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX sales_withholdings_business_idx ON sales_withholdings (business_id, slip_date);

-- Customer down payments and credit (overpayments, credit notes beyond the
-- invoice balance). A liability until applied to an invoice. PPN on down
-- payments is not handled yet.
CREATE TABLE sales_deposits (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number      text          NOT NULL,
    date        date          NOT NULL,
    contact_id  uuid          NOT NULL,
    account_id  uuid,         -- cash/bank received into; null for credit from a payment or return
    payment_id  uuid          REFERENCES sales_payments(id) ON DELETE CASCADE,
    return_id   uuid,
    amount      numeric(20,2) NOT NULL CHECK (amount > 0),
    notes       text          NOT NULL DEFAULT '',
    state       text          NOT NULL DEFAULT 'posted' CHECK (state IN ('posted','void')),
    created_by  uuid          REFERENCES users(id) ON DELETE SET NULL,
    created_at  timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);

CREATE TABLE sales_deposit_applications (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    deposit_id  uuid          NOT NULL REFERENCES sales_deposits(id),
    invoice_id  uuid          NOT NULL REFERENCES sales_invoices(id),
    date        date          NOT NULL,
    amount      numeric(20,2) NOT NULL CHECK (amount > 0),
    state       text          NOT NULL DEFAULT 'posted' CHECK (state IN ('posted','void')),
    created_at  timestamptz   NOT NULL DEFAULT now()
);
CREATE INDEX sales_deposit_applications_invoice_idx ON sales_deposit_applications (invoice_id);
CREATE INDEX sales_deposit_applications_deposit_idx ON sales_deposit_applications (deposit_id);

-- Sales return / credit note against an invoice.
CREATE TABLE sales_returns (
    id             uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id    uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number         text          NOT NULL,
    date           date          NOT NULL,
    contact_id     uuid          NOT NULL,
    invoice_id     uuid          NOT NULL REFERENCES sales_invoices(id),
    warehouse_id   uuid,
    reason         text          NOT NULL DEFAULT '',
    dpp            numeric(20,2) NOT NULL DEFAULT 0,
    ppn            numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm          numeric(20,2) NOT NULL DEFAULT 0,
    total          numeric(20,2) NOT NULL DEFAULT 0,
    ar_amount      numeric(20,2) NOT NULL DEFAULT 0, -- taken off the invoice balance
    refund_amount  numeric(20,2) NOT NULL DEFAULT 0, -- paid back from refund_account_id
    credit_amount  numeric(20,2) NOT NULL DEFAULT 0, -- kept as customer credit (a sales_deposits row)
    refund_account_id uuid,
    state          text          NOT NULL DEFAULT 'posted' CHECK (state IN ('posted','void')),
    created_by     uuid          REFERENCES users(id) ON DELETE SET NULL,
    created_at     timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id),
    FOREIGN KEY (business_id, refund_account_id) REFERENCES accounts (business_id, id)
);
CREATE TABLE sales_return_lines (
    id               uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id      uuid          NOT NULL,
    doc_id           uuid          NOT NULL REFERENCES sales_returns(id) ON DELETE CASCADE,
    line_no          integer       NOT NULL,
    item_id          uuid,
    description      text          NOT NULL DEFAULT '',
    qty              numeric(20,4) NOT NULL CHECK (qty >= 0),
    unit_id          uuid,
    base_qty         numeric(20,4) NOT NULL DEFAULT 0,
    unit_price       numeric(20,2) NOT NULL DEFAULT 0 CHECK (unit_price >= 0),
    discount_percent numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount  numeric(20,2) NOT NULL DEFAULT 0,
    tax_ids          uuid[]        NOT NULL DEFAULT '{}',
    tax_group_id     uuid,
    account_id       uuid,
    warehouse_id     uuid,
    gross            numeric(20,2) NOT NULL DEFAULT 0,
    line_discount    numeric(20,2) NOT NULL DEFAULT 0,
    doc_discount     numeric(20,2) NOT NULL DEFAULT 0,
    net              numeric(20,2) NOT NULL DEFAULT 0,
    dpp              numeric(20,2) NOT NULL DEFAULT 0,
    other_dpp        numeric(20,2) NOT NULL DEFAULT 0,
    ppn              numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm            numeric(20,2) NOT NULL DEFAULT 0,
    total            numeric(20,2) NOT NULL DEFAULT 0,
    taxes            jsonb         NOT NULL DEFAULT '[]'::jsonb,
    cost             numeric(20,2) NOT NULL DEFAULT 0,
    quote_line_id    uuid,
    order_line_id    uuid,
    delivery_line_id uuid,
    invoice_line_id  uuid,
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id),
    FOREIGN KEY (business_id, unit_id) REFERENCES units (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX sales_return_lines_doc_idx ON sales_return_lines (doc_id, line_no);

-- Everything that reduced an invoice's receivable, with its date.
CREATE VIEW sales_invoice_credits AS
    SELECT l.business_id, l.invoice_id, p.date, l.amount, 'sales_payment'::text AS source_type, p.id AS source_id, p.number AS source_number
      FROM sales_payment_lines l JOIN sales_payments p ON p.id = l.payment_id WHERE p.state = 'posted'
    UNION ALL
    SELECT a.business_id, a.invoice_id, a.date, a.amount, 'sales_deposit_application', a.id, d.number
      FROM sales_deposit_applications a JOIN sales_deposits d ON d.id = a.deposit_id WHERE a.state = 'posted'
    UNION ALL
    SELECT r.business_id, r.invoice_id, r.date, r.ar_amount, 'sales_return', r.id, r.number
      FROM sales_returns r WHERE r.state = 'posted' AND r.ar_amount > 0;

-- "Saya sudah bayar": the customer's claim from the public invoice page. It
-- posts nothing; accepting it (or matching a bank line) records a payment.
CREATE TABLE payment_claims (
    id                 uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id        uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    invoice_id         uuid          NOT NULL REFERENCES sales_invoices(id) ON DELETE CASCADE,
    payer_name         text          NOT NULL,
    amount             numeric(20,2) NOT NULL CHECK (amount > 0),
    paid_date          date          NOT NULL,
    note               text          NOT NULL DEFAULT '',
    proof_key          text          NOT NULL DEFAULT '',
    proof_file_name    text          NOT NULL DEFAULT '',
    proof_content_type text          NOT NULL DEFAULT '',
    proof_size         bigint        NOT NULL DEFAULT 0,
    status             text          NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','accepted','rejected')),
    payment_id         uuid          REFERENCES sales_payments(id) ON DELETE SET NULL,
    reject_reason      text          NOT NULL DEFAULT '',
    reviewed_by        uuid          REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at        timestamptz,
    client_ip          text          NOT NULL DEFAULT '',
    created_at         timestamptz   NOT NULL DEFAULT now()
);
CREATE INDEX payment_claims_business_idx ON payment_claims (business_id, status, created_at DESC);
CREATE INDEX payment_claims_invoice_idx ON payment_claims (invoice_id);

-- Automatic reminders already sent, so the daily job sends each once.
CREATE TABLE sales_invoice_reminders (
    invoice_id  uuid        NOT NULL REFERENCES sales_invoices(id) ON DELETE CASCADE,
    days_offset integer     NOT NULL,
    sent_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (invoice_id, days_offset)
);

-- +goose Down
DROP TABLE sales_invoice_reminders;
DROP TABLE payment_claims;
DROP VIEW sales_invoice_credits;
DROP TABLE sales_return_lines;
DROP TABLE sales_returns;
DROP TABLE sales_deposit_applications;
DROP TABLE sales_deposits;
DROP TABLE sales_withholdings;
DROP TABLE sales_payment_lines;
DROP TABLE sales_payments;
DROP TABLE sales_invoice_lines;
DROP TABLE sales_invoices;
DROP TABLE delivery_lines;
DROP TABLE deliveries;
DROP TABLE sales_order_lines;
DROP TABLE sales_orders;
DROP TABLE sales_quote_lines;
DROP TABLE sales_quotes;
