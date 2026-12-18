-- +goose Up
-- One contact list for customers, suppliers and employees (PRO-1993): a
-- company you both buy from and sell to is one row with both flags.
CREATE TABLE contacts (
    id                         uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id                uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    code                       text          NOT NULL,
    name                       text          NOT NULL,
    company                    text          NOT NULL DEFAULT '',
    is_customer                boolean       NOT NULL DEFAULT false,
    is_supplier                boolean       NOT NULL DEFAULT false,
    is_employee                boolean       NOT NULL DEFAULT false,
    -- Foreign suppliers (e.g. digital services charging PPN PMSE) skip the
    -- local tax identity and input VAT handling.
    is_foreign                 boolean       NOT NULL DEFAULT false,
    emails                     text[]        NOT NULL DEFAULT '{}',
    phones                     text[]        NOT NULL DEFAULT '{}',
    billing_address            text          NOT NULL DEFAULT '',
    billing_city               text          NOT NULL DEFAULT '',
    billing_postal_code        text          NOT NULL DEFAULT '',
    shipping_address           text          NOT NULL DEFAULT '',
    shipping_city              text          NOT NULL DEFAULT '',
    shipping_postal_code       text          NOT NULL DEFAULT '',
    -- Tax identity.
    tax_id_type                text          NOT NULL DEFAULT 'NPWP' CHECK (tax_id_type IN ('NIK','NPWP','PASSPORT','OTHER')),
    tax_id_number              text          NOT NULL DEFAULT '',
    taxpayer_name              text          NOT NULL DEFAULT '',
    nitku                      text          NOT NULL DEFAULT '' CHECK (nitku = '' OR nitku ~ '^[0-9]{22}$'),
    nppkp                      text          NOT NULL DEFAULT '',
    is_pkp                     boolean       NOT NULL DEFAULT false,
    country_code               text          NOT NULL DEFAULT 'IDN',
    tax_address_same           boolean       NOT NULL DEFAULT true,
    tax_address                text          NOT NULL DEFAULT '',
    prices_include_tax         boolean       NOT NULL DEFAULT false,
    sales_transaction_type     text          NOT NULL DEFAULT 'CTAS_INVOICE'
                                   CHECK (sales_transaction_type IN ('CTAS_INVOICE','CTAS_DELIVERY','CTAS_EXPORT','DIGUNGGUNG')),
    sales_transaction_code     text          NOT NULL DEFAULT '04' CHECK (sales_transaction_code ~ '^(0[1-9]|10)$'),
    purchase_transaction_type  text          NOT NULL DEFAULT 'CTAS_INVOICE'
                                   CHECK (purchase_transaction_type IN ('CTAS_INVOICE','IMPORT','DOMESTIC_ACQUISITION','NON_CREDITABLE','DIGUNGGUNG')),
    purchase_transaction_code  text          NOT NULL DEFAULT '04' CHECK (purchase_transaction_code ~ '^(0[1-9]|10)$'),
    -- Terms and overrides.
    payment_terms_days         integer       NOT NULL DEFAULT 0 CHECK (payment_terms_days >= 0),
    credit_limit               numeric(20,2) NOT NULL DEFAULT 0 CHECK (credit_limit >= 0),
    ar_account_id              uuid,
    ap_account_id              uuid,
    notes                      text          NOT NULL DEFAULT '',
    is_archived                boolean       NOT NULL DEFAULT false,
    created_at                 timestamptz   NOT NULL DEFAULT now(),
    updated_at                 timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, code),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, ar_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, ap_account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX contacts_business_name_idx ON contacts (business_id, lower(name));

-- Journal lines may only reference contacts of the same business. NOT VALID
-- so the migration never fails on rows written before contacts existed; new
-- and updated rows are checked.
ALTER TABLE journal_lines ADD CONSTRAINT journal_lines_contact_fk
    FOREIGN KEY (business_id, contact_id) REFERENCES contacts (business_id, id) NOT VALID;

-- +goose Down
ALTER TABLE journal_lines DROP CONSTRAINT journal_lines_contact_fk;
DROP TABLE contacts;
