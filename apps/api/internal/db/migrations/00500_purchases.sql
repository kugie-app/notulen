-- +goose Up
-- Purchases (PRO-2001, PRO-1995): order -> goods receipt -> bill -> payment,
-- with supplier down payments, returns, invoice exchange (tukar faktur) and
-- the PPh we withhold from suppliers. Amounts numeric(20,2), quantities
-- numeric(20,4). Quantities on lines are in the line's unit; base_qty is in
-- the item's base unit (what moves stock).

CREATE TABLE purchase_orders (
    id                 uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id        uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number             text          NOT NULL,
    date               date          NOT NULL,
    expected_date      date,
    supplier_id        uuid          NOT NULL,
    supplier_ref       text          NOT NULL DEFAULT '',
    warehouse_id       uuid,
    prices_include_tax boolean       NOT NULL DEFAULT false,
    transaction_code   text          NOT NULL DEFAULT '',
    discount_percent   numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount    numeric(20,2) NOT NULL DEFAULT 0,
    subtotal           numeric(20,2) NOT NULL DEFAULT 0,
    discount           numeric(20,2) NOT NULL DEFAULT 0,
    dpp                numeric(20,2) NOT NULL DEFAULT 0,
    ppn                numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm              numeric(20,2) NOT NULL DEFAULT 0,
    total              numeric(20,2) NOT NULL DEFAULT 0,
    status             text          NOT NULL DEFAULT 'open' CHECK (status IN ('open','partial','received','closed','void')),
    memo               text          NOT NULL DEFAULT '',
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, supplier_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX purchase_orders_supplier_idx ON purchase_orders (business_id, supplier_id, date);

CREATE TABLE purchase_order_lines (
    id               uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id         uuid          NOT NULL REFERENCES purchase_orders(id) ON DELETE CASCADE,
    business_id      uuid          NOT NULL,
    line_no          integer       NOT NULL,
    item_id          uuid,
    account_id       uuid,
    description      text          NOT NULL DEFAULT '',
    qty              numeric(20,4) NOT NULL CHECK (qty > 0),
    unit_id          uuid,
    base_qty         numeric(20,4) NOT NULL DEFAULT 0,
    unit_price       numeric(20,4) NOT NULL DEFAULT 0,
    discount_percent numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount  numeric(20,2) NOT NULL DEFAULT 0,
    tax_ids          uuid[]        NOT NULL DEFAULT '{}',
    dpp              numeric(20,2) NOT NULL DEFAULT 0,
    ppn              numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm            numeric(20,2) NOT NULL DEFAULT 0,
    total            numeric(20,2) NOT NULL DEFAULT 0,
    -- cost per line unit excluding creditable PPN: what a goods receipt
    -- values the stock at.
    unit_cost        numeric(20,4) NOT NULL DEFAULT 0,
    qty_received     numeric(20,4) NOT NULL DEFAULT 0,
    qty_billed       numeric(20,4) NOT NULL DEFAULT 0,
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, unit_id) REFERENCES units (business_id, id)
);
CREATE INDEX purchase_order_lines_order_idx ON purchase_order_lines (order_id, line_no);

CREATE TABLE goods_receipts (
    id           uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id  uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number       text          NOT NULL,
    date         date          NOT NULL,
    supplier_id  uuid          NOT NULL,
    order_id     uuid,
    warehouse_id uuid          NOT NULL,
    supplier_ref text          NOT NULL DEFAULT '',
    total        numeric(20,2) NOT NULL DEFAULT 0,
    status       text          NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','billed','void')),
    memo         text          NOT NULL DEFAULT '',
    created_at   timestamptz   NOT NULL DEFAULT now(),
    updated_at   timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, supplier_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, order_id) REFERENCES purchase_orders (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX goods_receipts_supplier_idx ON goods_receipts (business_id, supplier_id, date);

CREATE TABLE goods_receipt_lines (
    id            uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    receipt_id    uuid          NOT NULL REFERENCES goods_receipts(id) ON DELETE CASCADE,
    business_id   uuid          NOT NULL,
    line_no       integer       NOT NULL,
    order_line_id uuid          REFERENCES purchase_order_lines(id),
    item_id       uuid          NOT NULL,
    description   text          NOT NULL DEFAULT '',
    qty           numeric(20,4) NOT NULL CHECK (qty > 0),
    unit_id       uuid,
    base_qty      numeric(20,4) NOT NULL,
    unit_cost     numeric(20,4) NOT NULL DEFAULT 0,
    total         numeric(20,2) NOT NULL DEFAULT 0,
    qty_billed    numeric(20,4) NOT NULL DEFAULT 0,
    value_billed  numeric(20,2) NOT NULL DEFAULT 0,
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id),
    FOREIGN KEY (business_id, unit_id) REFERENCES units (business_id, id)
);
CREATE INDEX goods_receipt_lines_receipt_idx ON goods_receipt_lines (receipt_id, line_no);

-- Supplier bills. transaction_type and transaction_code are the input VAT
-- fields (PRO-1995); tax_invoice_number is the supplier's faktur pajak
-- number (NSFP). When ppn_creditable is false the PPN is part of the cost.
CREATE TABLE purchase_bills (
    id                      uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id             uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number                  text          NOT NULL,
    date                    date          NOT NULL,
    due_date                date          NOT NULL,
    supplier_id             uuid          NOT NULL,
    supplier_invoice_number text          NOT NULL DEFAULT '',
    order_id                uuid,
    warehouse_id            uuid,
    prices_include_tax      boolean       NOT NULL DEFAULT false,
    transaction_type        text          NOT NULL DEFAULT 'CTAS_INVOICE'
                                CHECK (transaction_type IN ('CTAS_INVOICE','IMPORT','DOMESTIC_ACQUISITION','NON_CREDITABLE','DIGUNGGUNG')),
    transaction_code        text          NOT NULL DEFAULT '',
    tax_invoice_number      text          NOT NULL DEFAULT '',
    tax_invoice_date        date,
    ppn_creditable          boolean       NOT NULL DEFAULT true,
    discount_percent        numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount         numeric(20,2) NOT NULL DEFAULT 0,
    subtotal                numeric(20,2) NOT NULL DEFAULT 0,
    discount                numeric(20,2) NOT NULL DEFAULT 0,
    dpp                     numeric(20,2) NOT NULL DEFAULT 0,
    other_dpp               numeric(20,2) NOT NULL DEFAULT 0,
    ppn                     numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm                   numeric(20,2) NOT NULL DEFAULT 0,
    total                   numeric(20,2) NOT NULL DEFAULT 0,
    withholding             numeric(20,2) NOT NULL DEFAULT 0,
    amount_due              numeric(20,2) NOT NULL DEFAULT 0,
    -- settled by payments (incl. payment discounts) and down payments
    paid                    numeric(20,2) NOT NULL DEFAULT 0,
    -- settled by returns
    credited                numeric(20,2) NOT NULL DEFAULT 0,
    balance                 numeric(20,2) NOT NULL DEFAULT 0,
    status                  text          NOT NULL DEFAULT 'open' CHECK (status IN ('open','partial','paid','void')),
    memo                    text          NOT NULL DEFAULT '',
    created_at              timestamptz   NOT NULL DEFAULT now(),
    updated_at              timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, supplier_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, order_id) REFERENCES purchase_orders (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX purchase_bills_supplier_idx ON purchase_bills (business_id, supplier_id, date);
CREATE INDEX purchase_bills_due_idx ON purchase_bills (business_id, due_date) WHERE status IN ('open','partial');

-- line_type: item (a product or service), account (an expense or other
-- account without an item) or asset (registers a fixed asset).
CREATE TABLE purchase_bill_lines (
    id                uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    bill_id           uuid          NOT NULL REFERENCES purchase_bills(id) ON DELETE CASCADE,
    business_id       uuid          NOT NULL,
    line_no           integer       NOT NULL,
    line_type         text          NOT NULL DEFAULT 'item' CHECK (line_type IN ('item','account','asset')),
    item_id           uuid,
    account_id        uuid,
    asset_category_id uuid,
    asset_name        text          NOT NULL DEFAULT '',
    asset_id          uuid,
    order_line_id     uuid          REFERENCES purchase_order_lines(id),
    receipt_line_id   uuid          REFERENCES goods_receipt_lines(id),
    description       text          NOT NULL DEFAULT '',
    qty               numeric(20,4) NOT NULL CHECK (qty > 0),
    unit_id           uuid,
    base_qty          numeric(20,4) NOT NULL DEFAULT 0,
    unit_price        numeric(20,4) NOT NULL DEFAULT 0,
    discount_percent  numeric(9,4)  NOT NULL DEFAULT 0,
    discount_amount   numeric(20,2) NOT NULL DEFAULT 0,
    tax_ids           uuid[]        NOT NULL DEFAULT '{}',
    dpp               numeric(20,2) NOT NULL DEFAULT 0,
    ppn               numeric(20,2) NOT NULL DEFAULT 0,
    ppnbm             numeric(20,2) NOT NULL DEFAULT 0,
    total             numeric(20,2) NOT NULL DEFAULT 0,
    -- cost: what the line debits (DPP + PPnBM, + PPN when not creditable)
    cost              numeric(20,2) NOT NULL DEFAULT 0,
    -- grni_amount: the part of cost that clears goods received not invoiced
    grni_amount       numeric(20,2) NOT NULL DEFAULT 0,
    qty_returned      numeric(20,4) NOT NULL DEFAULT 0,
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, unit_id) REFERENCES units (business_id, id)
    -- asset_category_id is checked by the assets module (its table is
    -- created by a later migration).
);
CREATE INDEX purchase_bill_lines_bill_idx ON purchase_bill_lines (bill_id, line_no);
CREATE INDEX purchase_bill_lines_receipt_idx ON purchase_bill_lines (receipt_line_id) WHERE receipt_line_id IS NOT NULL;
CREATE INDEX purchase_bill_lines_order_idx ON purchase_bill_lines (order_line_id) WHERE order_line_id IS NOT NULL;

-- Per-tax totals of a bill, as tax.Calculate returned them.
CREATE TABLE purchase_bill_taxes (
    bill_id        uuid          NOT NULL REFERENCES purchase_bills(id) ON DELETE CASCADE,
    business_id    uuid          NOT NULL,
    tax_id         uuid          NOT NULL,
    code           text          NOT NULL,
    kind           text          NOT NULL,
    rate           numeric(9,4)  NOT NULL,
    is_withholding boolean       NOT NULL,
    base           numeric(20,2) NOT NULL,
    other_base     numeric(20,2) NOT NULL,
    amount         numeric(20,2) NOT NULL,
    PRIMARY KEY (bill_id, tax_id)
);

-- PPh we withheld from a supplier on a bill, with our withholding slip
-- (bukti potong) number and date for the e-Bupot export.
CREATE TABLE purchase_withholdings (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    bill_id     uuid          NOT NULL REFERENCES purchase_bills(id) ON DELETE CASCADE,
    supplier_id uuid          NOT NULL,
    date        date          NOT NULL,
    tax_id      uuid          NOT NULL,
    kind        text          NOT NULL,
    object_code text          NOT NULL DEFAULT '',
    object_name text          NOT NULL DEFAULT '',
    rate        numeric(9,4)  NOT NULL,
    base        numeric(20,2) NOT NULL,
    amount      numeric(20,2) NOT NULL,
    slip_number text          NOT NULL DEFAULT '',
    slip_date   date,
    created_at  timestamptz   NOT NULL DEFAULT now(),
    updated_at  timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (bill_id, tax_id)
);
CREATE INDEX purchase_withholdings_period_idx ON purchase_withholdings (business_id, date);

-- Supplier down payments. A down payment made by overpaying a payment has
-- payment_id set and is posted by that payment.
CREATE TABLE purchase_deposits (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number      text          NOT NULL,
    date        date          NOT NULL,
    supplier_id uuid          NOT NULL,
    account_id  uuid,
    payment_id  uuid,
    return_id   uuid,
    amount      numeric(20,2) NOT NULL CHECK (amount > 0),
    applied     numeric(20,2) NOT NULL DEFAULT 0,
    reference   text          NOT NULL DEFAULT '',
    memo        text          NOT NULL DEFAULT '',
    status      text          NOT NULL DEFAULT 'open' CHECK (status IN ('open','applied','void')),
    created_at  timestamptz   NOT NULL DEFAULT now(),
    updated_at  timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, supplier_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);

CREATE TABLE purchase_deposit_applications (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    deposit_id  uuid          NOT NULL REFERENCES purchase_deposits(id),
    bill_id     uuid          NOT NULL REFERENCES purchase_bills(id),
    date        date          NOT NULL,
    amount      numeric(20,2) NOT NULL CHECK (amount > 0),
    created_at  timestamptz   NOT NULL DEFAULT now()
);
CREATE INDEX purchase_deposit_applications_bill_idx ON purchase_deposit_applications (bill_id);
CREATE INDEX purchase_deposit_applications_deposit_idx ON purchase_deposit_applications (deposit_id);

-- Payments to one supplier, allocated to several bills. Giro and cheque
-- payments post to giro_payable until cleared.
CREATE TABLE purchase_payments (
    id                 uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id        uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number             text          NOT NULL,
    date               date          NOT NULL,
    supplier_id        uuid          NOT NULL,
    account_id         uuid          NOT NULL,
    method             text          NOT NULL DEFAULT 'bank_transfer'
                           CHECK (method IN ('cash','bank_transfer','giro','cheque','credit_card','other')),
    giro_number        text          NOT NULL DEFAULT '',
    giro_due_date      date,
    giro_cleared_date  date,
    amount             numeric(20,2) NOT NULL CHECK (amount >= 0),
    bank_charges       numeric(20,2) NOT NULL DEFAULT 0 CHECK (bank_charges >= 0),
    allocated          numeric(20,2) NOT NULL DEFAULT 0,
    discount           numeric(20,2) NOT NULL DEFAULT 0,
    overpayment        numeric(20,2) NOT NULL DEFAULT 0,
    reference          text          NOT NULL DEFAULT '',
    memo               text          NOT NULL DEFAULT '',
    status             text          NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','void')),
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, supplier_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX purchase_payments_supplier_idx ON purchase_payments (business_id, supplier_id, date);

CREATE TABLE purchase_payment_allocations (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id  uuid          NOT NULL REFERENCES purchase_payments(id) ON DELETE CASCADE,
    business_id uuid          NOT NULL,
    bill_id     uuid          NOT NULL REFERENCES purchase_bills(id),
    amount      numeric(20,2) NOT NULL DEFAULT 0 CHECK (amount >= 0),
    discount    numeric(20,2) NOT NULL DEFAULT 0 CHECK (discount >= 0),
    CHECK (amount + discount > 0)
);
CREATE INDEX purchase_payment_allocations_bill_idx ON purchase_payment_allocations (bill_id);

-- Returns to supplier, always against a bill (nota retur / debit note).
CREATE TABLE purchase_returns (
    id                 uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id        uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number             text          NOT NULL,
    date               date          NOT NULL,
    supplier_id        uuid          NOT NULL,
    bill_id            uuid          NOT NULL,
    warehouse_id       uuid,
    return_note_number text          NOT NULL DEFAULT '',
    dpp                numeric(20,2) NOT NULL DEFAULT 0,
    ppn                numeric(20,2) NOT NULL DEFAULT 0,
    total              numeric(20,2) NOT NULL DEFAULT 0,
    applied_to_bill    numeric(20,2) NOT NULL DEFAULT 0,
    memo               text          NOT NULL DEFAULT '',
    status             text          NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','void')),
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, supplier_id) REFERENCES contacts (business_id, id),
    FOREIGN KEY (business_id, bill_id) REFERENCES purchase_bills (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);

CREATE TABLE purchase_return_lines (
    id           uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    return_id    uuid          NOT NULL REFERENCES purchase_returns(id) ON DELETE CASCADE,
    business_id  uuid          NOT NULL,
    line_no      integer       NOT NULL,
    bill_line_id uuid          NOT NULL REFERENCES purchase_bill_lines(id),
    item_id      uuid,
    description  text          NOT NULL DEFAULT '',
    qty          numeric(20,4) NOT NULL CHECK (qty > 0),
    base_qty     numeric(20,4) NOT NULL DEFAULT 0,
    dpp          numeric(20,2) NOT NULL DEFAULT 0,
    ppn          numeric(20,2) NOT NULL DEFAULT 0,
    total        numeric(20,2) NOT NULL DEFAULT 0,
    cost         numeric(20,2) NOT NULL DEFAULT 0
);

-- Invoice exchange (tukar faktur): which supplier bills we received on a
-- date and when we plan to pay them. No ledger effect.
CREATE TABLE invoice_exchanges (
    id                    uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id           uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number                text          NOT NULL,
    date                  date          NOT NULL,
    supplier_id           uuid          NOT NULL,
    planned_payment_date  date,
    total                 numeric(20,2) NOT NULL DEFAULT 0,
    status                text          NOT NULL DEFAULT 'open' CHECK (status IN ('open','scheduled','paid','cancelled')),
    memo                  text          NOT NULL DEFAULT '',
    created_at            timestamptz   NOT NULL DEFAULT now(),
    updated_at            timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    FOREIGN KEY (business_id, supplier_id) REFERENCES contacts (business_id, id)
);

CREATE TABLE invoice_exchange_bills (
    exchange_id uuid          NOT NULL REFERENCES invoice_exchanges(id) ON DELETE CASCADE,
    business_id uuid          NOT NULL,
    bill_id     uuid          NOT NULL REFERENCES purchase_bills(id),
    amount      numeric(20,2) NOT NULL DEFAULT 0,
    PRIMARY KEY (exchange_id, bill_id)
);

-- +goose Down
DROP TABLE invoice_exchange_bills;
DROP TABLE invoice_exchanges;
DROP TABLE purchase_return_lines;
DROP TABLE purchase_returns;
DROP TABLE purchase_payment_allocations;
DROP TABLE purchase_payments;
DROP TABLE purchase_deposit_applications;
DROP TABLE purchase_deposits;
DROP TABLE purchase_withholdings;
DROP TABLE purchase_bill_taxes;
DROP TABLE purchase_bill_lines;
DROP TABLE purchase_bills;
DROP TABLE goods_receipt_lines;
DROP TABLE goods_receipts;
DROP TABLE purchase_order_lines;
DROP TABLE purchase_orders;
