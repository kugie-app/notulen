-- +goose Up
CREATE TABLE units (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    code        text        NOT NULL,
    name        text        NOT NULL,
    is_archived boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, code),
    UNIQUE (business_id, id)
);

CREATE TABLE item_categories (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    name        text        NOT NULL,
    is_archived boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, name),
    UNIQUE (business_id, id)
);

-- Products and services (PRO-2003, PRO-1996). coretax_code is the 6-digit
-- DJP goods/service reference code carried on every Coretax XML line.
CREATE TABLE items (
    id                   uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id          uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    code                 text          NOT NULL,
    name                 text          NOT NULL,
    description          text          NOT NULL DEFAULT '',
    type                 text          NOT NULL DEFAULT 'inventory' CHECK (type IN ('inventory','non_inventory','service')),
    category_id          uuid,
    unit_id              uuid,
    sku                  text          NOT NULL DEFAULT '',
    barcode              text          NOT NULL DEFAULT '',
    sell_price           numeric(20,2) NOT NULL DEFAULT 0 CHECK (sell_price >= 0),
    buy_price            numeric(20,2) NOT NULL DEFAULT 0 CHECK (buy_price >= 0),
    sales_tax_id         uuid,
    purchase_tax_id      uuid,
    coretax_code         text          NOT NULL DEFAULT '' CHECK (coretax_code = '' OR coretax_code ~ '^[0-9]{6}$'),
    coretax_kind         text          NOT NULL DEFAULT 'goods' CHECK (coretax_kind IN ('goods','service')),
    income_account_id    uuid,
    expense_account_id   uuid,
    inventory_account_id uuid,
    cogs_account_id      uuid,
    costing_method       text          NOT NULL DEFAULT 'average' CHECK (costing_method IN ('fifo','average')),
    track_stock          boolean       NOT NULL DEFAULT true,
    min_stock            numeric(20,4) NOT NULL DEFAULT 0,
    is_archived          boolean       NOT NULL DEFAULT false,
    created_at           timestamptz   NOT NULL DEFAULT now(),
    updated_at           timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, code),
    UNIQUE (business_id, id),
    CHECK (type = 'inventory' OR track_stock = false),
    FOREIGN KEY (business_id, category_id) REFERENCES item_categories (business_id, id),
    FOREIGN KEY (business_id, unit_id) REFERENCES units (business_id, id),
    FOREIGN KEY (business_id, sales_tax_id) REFERENCES taxes (business_id, id),
    FOREIGN KEY (business_id, purchase_tax_id) REFERENCES taxes (business_id, id),
    FOREIGN KEY (business_id, income_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, expense_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, inventory_account_id) REFERENCES accounts (business_id, id),
    FOREIGN KEY (business_id, cogs_account_id) REFERENCES accounts (business_id, id)
);
CREATE INDEX items_business_name_idx ON items (business_id, lower(name));

-- Secondary units: 1 <unit> = factor × the item's base unit (e.g. 1 box = 12 pcs).
CREATE TABLE item_units (
    item_id     uuid          NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    business_id uuid          NOT NULL,
    unit_id     uuid          NOT NULL,
    factor      numeric(20,4) NOT NULL CHECK (factor > 0),
    sell_price  numeric(20,2),
    PRIMARY KEY (item_id, unit_id),
    FOREIGN KEY (business_id, unit_id) REFERENCES units (business_id, id)
);

-- +goose Down
DROP TABLE item_units;
DROP TABLE items;
DROP TABLE item_categories;
DROP TABLE units;
