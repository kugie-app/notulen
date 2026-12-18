-- +goose Up
CREATE TABLE warehouses (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    code        text        NOT NULL,
    name        text        NOT NULL,
    address     text        NOT NULL DEFAULT '',
    is_default  boolean     NOT NULL DEFAULT false,
    is_archived boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, code),
    UNIQUE (business_id, id)
);
CREATE UNIQUE INDEX warehouses_one_default ON warehouses (business_id) WHERE is_default;

CREATE TABLE inventory_settings (
    business_id          uuid    PRIMARY KEY REFERENCES businesses(id) ON DELETE CASCADE,
    allow_negative_stock boolean NOT NULL DEFAULT false
);

-- Running quantity and value per item and warehouse. Average cost is
-- value / qty. Rows are locked (FOR UPDATE) by every stock movement.
CREATE TABLE stock_balances (
    business_id  uuid          NOT NULL,
    item_id      uuid          NOT NULL,
    warehouse_id uuid          NOT NULL,
    qty          numeric(20,4) NOT NULL DEFAULT 0,
    value        numeric(20,2) NOT NULL DEFAULT 0,
    last_unit_cost numeric(20,4) NOT NULL DEFAULT 0,
    PRIMARY KEY (business_id, item_id, warehouse_id),
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id) ON DELETE CASCADE,
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id) ON DELETE CASCADE
);

-- The stock ledger. One row per item movement; qty_in or qty_out is set.
-- total_cost is the value moved (cost of goods for an issue).
CREATE TABLE stock_moves (
    id             uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    seq            bigint        GENERATED ALWAYS AS IDENTITY,
    business_id    uuid          NOT NULL,
    item_id        uuid          NOT NULL,
    warehouse_id   uuid          NOT NULL,
    date           date          NOT NULL,
    qty_in         numeric(20,4) NOT NULL DEFAULT 0 CHECK (qty_in >= 0),
    qty_out        numeric(20,4) NOT NULL DEFAULT 0 CHECK (qty_out >= 0),
    unit_cost      numeric(20,4) NOT NULL DEFAULT 0,
    total_cost     numeric(20,2) NOT NULL DEFAULT 0,
    source_type    text          NOT NULL,
    source_id      uuid          NOT NULL,
    source_line_id uuid,
    source_number  text          NOT NULL DEFAULT '',
    created_at     timestamptz   NOT NULL DEFAULT now(),
    CHECK ((qty_in > 0) <> (qty_out > 0)),
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE INDEX stock_moves_item_idx ON stock_moves (business_id, item_id, warehouse_id, date, seq);
CREATE INDEX stock_moves_source_idx ON stock_moves (business_id, source_type, source_id);

-- FIFO cost layers, one per receipt of a FIFO item.
CREATE TABLE stock_layers (
    id              uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    seq             bigint        GENERATED ALWAYS AS IDENTITY,
    business_id     uuid          NOT NULL,
    item_id         uuid          NOT NULL,
    warehouse_id    uuid          NOT NULL,
    move_id         uuid          NOT NULL REFERENCES stock_moves(id) ON DELETE CASCADE,
    date            date          NOT NULL,
    qty             numeric(20,4) NOT NULL,
    remaining_qty   numeric(20,4) NOT NULL CHECK (remaining_qty >= 0),
    unit_cost       numeric(20,4) NOT NULL,
    remaining_value numeric(20,2) NOT NULL
);
CREATE INDEX stock_layers_open_idx ON stock_layers (business_id, item_id, warehouse_id, date, seq) WHERE remaining_qty > 0;

-- Which layers an issue consumed, so reversing the issue restores them.
CREATE TABLE stock_layer_consumptions (
    move_id  uuid          NOT NULL REFERENCES stock_moves(id) ON DELETE CASCADE,
    layer_id uuid          NOT NULL REFERENCES stock_layers(id) ON DELETE CASCADE,
    qty      numeric(20,4) NOT NULL,
    cost     numeric(20,2) NOT NULL,
    PRIMARY KEY (move_id, layer_id)
);

-- Stock documents owned by the inventory module.
CREATE TABLE stock_adjustments (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id  uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number       text        NOT NULL,
    date         date        NOT NULL,
    warehouse_id uuid        NOT NULL,
    reason       text        NOT NULL DEFAULT '',
    account_id   uuid,       -- offset account; default mapping inventory_adjustment
    memo         text        NOT NULL DEFAULT '',
    status       text        NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','void')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE TABLE stock_adjustment_lines (
    id            uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    adjustment_id uuid          NOT NULL REFERENCES stock_adjustments(id) ON DELETE CASCADE,
    business_id   uuid          NOT NULL,
    line_no       integer       NOT NULL,
    item_id       uuid          NOT NULL,
    qty           numeric(20,4) NOT NULL CHECK (qty <> 0), -- positive adds stock, negative removes it
    unit_cost     numeric(20,4) NOT NULL DEFAULT 0,        -- for additions; 0 means current average
    total_cost    numeric(20,2) NOT NULL DEFAULT 0,        -- value moved, signed
    description   text          NOT NULL DEFAULT '',
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id)
);

CREATE TABLE stock_transfers (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id       uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number            text        NOT NULL,
    date              date        NOT NULL,
    from_warehouse_id uuid        NOT NULL,
    to_warehouse_id   uuid        NOT NULL,
    received_date     date,
    memo              text        NOT NULL DEFAULT '',
    status            text        NOT NULL DEFAULT 'in_transit' CHECK (status IN ('in_transit','received','void')),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    CHECK (from_warehouse_id <> to_warehouse_id),
    FOREIGN KEY (business_id, from_warehouse_id) REFERENCES warehouses (business_id, id),
    FOREIGN KEY (business_id, to_warehouse_id) REFERENCES warehouses (business_id, id)
);
CREATE TABLE stock_transfer_lines (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    transfer_id uuid          NOT NULL REFERENCES stock_transfers(id) ON DELETE CASCADE,
    business_id uuid          NOT NULL,
    line_no     integer       NOT NULL,
    item_id     uuid          NOT NULL,
    qty         numeric(20,4) NOT NULL CHECK (qty > 0),
    total_cost  numeric(20,2) NOT NULL DEFAULT 0,
    description text          NOT NULL DEFAULT '',
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id)
);

-- Stock count (stock opname): a draft holds counted quantities; posting
-- compares them with the book quantity and adjusts the difference.
CREATE TABLE stock_counts (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id  uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    number       text        NOT NULL,
    date         date        NOT NULL,
    warehouse_id uuid        NOT NULL,
    account_id   uuid,
    memo         text        NOT NULL DEFAULT '',
    status       text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','void')),
    posted_at    timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, number),
    FOREIGN KEY (business_id, warehouse_id) REFERENCES warehouses (business_id, id),
    FOREIGN KEY (business_id, account_id) REFERENCES accounts (business_id, id)
);
CREATE TABLE stock_count_lines (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    count_id    uuid          NOT NULL REFERENCES stock_counts(id) ON DELETE CASCADE,
    business_id uuid          NOT NULL,
    line_no     integer       NOT NULL,
    item_id     uuid          NOT NULL,
    counted_qty numeric(20,4) NOT NULL CHECK (counted_qty >= 0),
    book_qty    numeric(20,4) NOT NULL DEFAULT 0,
    diff_qty    numeric(20,4) NOT NULL DEFAULT 0,
    total_cost  numeric(20,2) NOT NULL DEFAULT 0,
    description text          NOT NULL DEFAULT '',
    UNIQUE (count_id, item_id),
    FOREIGN KEY (business_id, item_id) REFERENCES items (business_id, id)
);

-- +goose Down
DROP TABLE stock_count_lines;
DROP TABLE stock_counts;
DROP TABLE stock_transfer_lines;
DROP TABLE stock_transfers;
DROP TABLE stock_adjustment_lines;
DROP TABLE stock_adjustments;
DROP TABLE stock_layer_consumptions;
DROP TABLE stock_layers;
DROP TABLE stock_moves;
DROP TABLE stock_balances;
DROP TABLE inventory_settings;
DROP TABLE warehouses;
