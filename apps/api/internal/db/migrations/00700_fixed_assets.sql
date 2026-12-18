-- +goose Up
-- Fixed assets (PRO-1999). Every asset carries two depreciation books: the
-- commercial book, which posts to the ledger, and the fiscal book under
-- UU PPh pasal 11 / PMK 72/2023, which is computed only and drives the
-- fiscal correction (koreksi fiskal) report.

-- Asset categories hold the defaults a new asset starts from. A null account
-- falls back to the account mapping (fixed_asset_default,
-- accumulated_depreciation_default, depreciation_expense_default).
CREATE TABLE asset_categories (
    id                     uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id            uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    name                   text        NOT NULL,
    asset_account_id       uuid,
    accumulated_account_id uuid,
    expense_account_id     uuid,
    method                 text        NOT NULL DEFAULT 'straight_line'
                           CHECK (method IN ('straight_line','declining_balance','none')),
    useful_life_months     integer     NOT NULL DEFAULT 48 CHECK (useful_life_months >= 0),
    fiscal_group           text        NOT NULL DEFAULT 'kelompok_1'
                           CHECK (fiscal_group IN ('bangunan_permanen','bangunan_tidak_permanen','kelompok_1','kelompok_2','kelompok_3','kelompok_4','tanah')),
    fiscal_method          text        NOT NULL DEFAULT 'straight_line'
                           CHECK (fiscal_method IN ('straight_line','declining_balance')),
    is_archived            boolean     NOT NULL DEFAULT false,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, name),
    UNIQUE (business_id, id),
    FOREIGN KEY (business_id, asset_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, accumulated_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, expense_account_id) REFERENCES accounts (business_id, id)
);

CREATE TABLE fixed_assets (
    id                         uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id                uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number                     text          NOT NULL,
    name                       text          NOT NULL,
    category_id                uuid,
    acquisition_date           date          NOT NULL,
    cost                       numeric(20,2) NOT NULL CHECK (cost >= 0),
    residual_value             numeric(20,2) NOT NULL DEFAULT 0 CHECK (residual_value >= 0),
    quantity                   numeric(20,4) NOT NULL DEFAULT 1,
    location                   text          NOT NULL DEFAULT '',
    contact_id                 uuid,          -- supplier
    description                text          NOT NULL DEFAULT '',
    depreciation_start         date          NOT NULL,
    status                     text          NOT NULL DEFAULT 'active'
                               CHECK (status IN ('active','disposed','fully_depreciated')),
    asset_account_id           uuid          NOT NULL,
    accumulated_account_id     uuid          NOT NULL,
    expense_account_id         uuid          NOT NULL,
    -- Commercial book.
    method                     text          NOT NULL CHECK (method IN ('straight_line','declining_balance','none')),
    useful_life_months         integer       NOT NULL DEFAULT 0 CHECK (useful_life_months >= 0),
    switch_to_straight_line    boolean       NOT NULL DEFAULT true,
    -- Fiscal book.
    fiscal_group               text          NOT NULL
                               CHECK (fiscal_group IN ('bangunan_permanen','bangunan_tidak_permanen','kelompok_1','kelompok_2','kelompok_3','kelompok_4','tanah')),
    fiscal_method              text          NOT NULL DEFAULT 'straight_line'
                               CHECK (fiscal_method IN ('straight_line','declining_balance')),
    -- Acquisition: paid_elsewhere posts nothing (e.g. it came in on a bill);
    -- credit posts Dr asset / Cr credit_account_id.
    acquisition_mode           text          NOT NULL DEFAULT 'paid_elsewhere'
                               CHECK (acquisition_mode IN ('paid_elsewhere','credit')),
    credit_account_id          uuid,
    -- Existing assets brought in with depreciation to date.
    opening_as_of              date,
    opening_accumulated        numeric(20,2) NOT NULL DEFAULT 0 CHECK (opening_accumulated >= 0),
    opening_fiscal_accumulated numeric(20,2) NOT NULL DEFAULT 0 CHECK (opening_fiscal_accumulated >= 0),
    -- Disposal.
    disposal_date              date,
    disposal_type              text          CHECK (disposal_type IN ('sale','write_off')),
    disposal_proceeds          numeric(20,2) NOT NULL DEFAULT 0,
    disposal_account_id        uuid,
    disposal_contact_id        uuid,
    disposal_gain_loss         numeric(20,2) NOT NULL DEFAULT 0, -- positive gain, negative loss
    created_at                 timestamptz   NOT NULL DEFAULT now(),
    updated_at                 timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    UNIQUE (business_id, id),
    CHECK (residual_value <= cost),
    FOREIGN KEY (business_id, category_id) REFERENCES asset_categories (business_id, id),
    FOREIGN KEY (business_id, asset_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, accumulated_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, expense_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, credit_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, disposal_account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX fixed_assets_business_idx ON fixed_assets (business_id, status);

-- One row per posted depreciation month. The partial unique index is what
-- makes the depreciation run idempotent: a month can only be live once.
CREATE TABLE asset_depreciations (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    asset_id    uuid          NOT NULL,
    period      date          NOT NULL CHECK (extract(day FROM period) = 1),
    amount      numeric(20,2) NOT NULL,
    entry_id    uuid          REFERENCES journal_entries(id),
    reversed_at timestamptz,
    created_at  timestamptz   NOT NULL DEFAULT now(),
    FOREIGN KEY (business_id, asset_id) REFERENCES fixed_assets (business_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX asset_depreciations_live_idx ON asset_depreciations (asset_id, period) WHERE reversed_at IS NULL;
CREATE INDEX asset_depreciations_business_idx ON asset_depreciations (business_id, period);

-- +goose Down
DROP TABLE asset_depreciations;
DROP TABLE fixed_assets;
DROP TABLE asset_categories;
