-- +goose Up
-- Tax master (PRO-1997). rate is a percent. other_base_num/den is the DPP
-- nilai lain ratio applied under transaction code 04 (11/12 for PPN 12%).
-- Accounts default from the ledger mapping keys when null.
CREATE TABLE taxes (
    id                  uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id         uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    code                text          NOT NULL,
    name                text          NOT NULL,
    kind                text          NOT NULL CHECK (kind IN ('PPN','PPNBM','PPH21','PPH22','PPH23','PPH4_2','PPH15','PPH26')),
    rate                numeric(9,4)  NOT NULL CHECK (rate >= 0 AND rate <= 100),
    is_withholding      boolean       NOT NULL DEFAULT false,
    other_base_num      integer       NOT NULL DEFAULT 0 CHECK (other_base_num >= 0),
    other_base_den      integer       NOT NULL DEFAULT 0 CHECK (other_base_den >= 0),
    sales_account_key   text          NOT NULL DEFAULT '',
    sales_account_id    uuid,
    purchase_account_key text         NOT NULL DEFAULT '',
    purchase_account_id uuid,
    pph_object_code     text          NOT NULL DEFAULT '',
    pph_object_name     text          NOT NULL DEFAULT '',
    effective_from      date,
    effective_to        date,
    description         text          NOT NULL DEFAULT '',
    is_archived         boolean       NOT NULL DEFAULT false,
    created_at          timestamptz   NOT NULL DEFAULT now(),
    updated_at          timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, code),
    UNIQUE (business_id, id),
    CHECK (effective_to IS NULL OR effective_from IS NULL OR effective_to >= effective_from),
    FOREIGN KEY (business_id, sales_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, purchase_account_id) REFERENCES accounts (business_id, id)
);

-- A tax group applies several taxes at once, e.g. PPN 12% + PPh 23 2%.
CREATE TABLE tax_groups (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    code        text        NOT NULL,
    name        text        NOT NULL,
    tax_ids     uuid[]      NOT NULL DEFAULT '{}',
    is_archived boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, code)
);

-- +goose Down
DROP TABLE tax_groups;
DROP TABLE taxes;
