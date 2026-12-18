-- +goose Up

-- Transaction date locks per member (PRO-2004): a member with
-- backdate_limit_days = N can't create, edit or void documents dated more
-- than N days before today (WIB). NULL means no limit. Owners are exempt.
ALTER TABLE memberships ADD COLUMN backdate_limit_days integer CHECK (backdate_limit_days IS NULL OR backdate_limit_days BETWEEN 0 AND 3650);

-- Full data exports of one business (PRO-1970): a ZIP of every business
-- table as JSON and CSV plus manifest.json, stored under the business prefix.
CREATE TABLE data_exports (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id  uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    status       text        NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','ready','failed')),
    object_key   text        NOT NULL DEFAULT '',
    size_bytes   bigint      NOT NULL DEFAULT 0,
    counts       jsonb       NOT NULL DEFAULT '{}'::jsonb,
    error        text        NOT NULL DEFAULT '',
    requested_by uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    finished_at  timestamptz
);
CREATE INDEX data_exports_business_idx ON data_exports (business_id, created_at DESC);

-- Nightly platform backups (pg_dump of the whole database) and their
-- retention. Not business data: no business_id.
CREATE TABLE platform_backups (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    object_key text        NOT NULL UNIQUE,
    size_bytes bigint      NOT NULL DEFAULT 0,
    taken_at   timestamptz NOT NULL,
    deleted_at timestamptz
);

-- Imports from other accounting apps' spreadsheet exports (PRO-1973/1974/1975).
CREATE TABLE imports (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id  uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    preset       text        NOT NULL DEFAULT '',
    status       text        NOT NULL DEFAULT 'uploaded' CHECK (status IN ('uploaded','queued','running','committed','failed','undone')),
    sheets       jsonb       NOT NULL DEFAULT '[]'::jsonb, -- detected or mapped sheets
    options      jsonb       NOT NULL DEFAULT '{}'::jsonb, -- opening_date, from, to
    summary      jsonb       NOT NULL DEFAULT '{}'::jsonb, -- per entity: created, skipped, failed
    error        text        NOT NULL DEFAULT '',
    created_by   uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    committed_at timestamptz,
    undone_at    timestamptz
);
CREATE INDEX imports_business_idx ON imports (business_id, created_at DESC);

CREATE TABLE import_files (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    import_id   uuid        NOT NULL REFERENCES imports(id) ON DELETE CASCADE,
    file_no     integer     NOT NULL,
    name        text        NOT NULL,
    data        bytea       NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (import_id, file_no)
);

-- What an import created, keyed by the source row so a re-run is a no-op and
-- undo knows what to void.
CREATE TABLE import_records (
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    import_id   uuid        NOT NULL REFERENCES imports(id) ON DELETE CASCADE,
    entity      text        NOT NULL,
    row_key     text        NOT NULL,
    entity_id   uuid        NOT NULL,
    seq         bigserial,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (import_id, entity, row_key)
);
CREATE INDEX import_records_key_idx ON import_records (business_id, entity, row_key);

CREATE TABLE import_log (
    id          bigserial   PRIMARY KEY,
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    import_id   uuid        NOT NULL REFERENCES imports(id) ON DELETE CASCADE,
    level       text        NOT NULL CHECK (level IN ('info','warning','error')),
    sheet       text        NOT NULL DEFAULT '',
    row_no      integer     NOT NULL DEFAULT 0,
    cell        text        NOT NULL DEFAULT '',
    code        text        NOT NULL DEFAULT '',
    message     text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX import_log_import_idx ON import_log (import_id, id);

-- +goose Down
DROP TABLE import_log;
DROP TABLE import_records;
DROP TABLE import_files;
DROP TABLE imports;
DROP TABLE platform_backups;
DROP TABLE data_exports;
ALTER TABLE memberships DROP COLUMN backdate_limit_days;
