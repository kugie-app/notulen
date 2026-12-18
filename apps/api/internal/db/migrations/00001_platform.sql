-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE users (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    email             citext      NOT NULL UNIQUE,
    name              text        NOT NULL DEFAULT '',
    email_verified_at timestamptz,
    password_hash     text,
    locale            text        NOT NULL DEFAULT 'id' CHECK (locale IN ('id','en')),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash   bytea       NOT NULL UNIQUE,
    ip_address   inet,
    user_agent   text,
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    revoked_at   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);

-- Single-use tokens: email verification, password reset and magic sign-in links.
CREATE TABLE auth_tokens (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    purpose    text        NOT NULL CHECK (purpose IN ('verify_email','reset_password','magic_link')),
    email      citext      NOT NULL,
    token_hash bytea       NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX auth_tokens_user_idx ON auth_tokens (user_id, purpose);

-- A business is the tenant. Every business-owned row carries business_id.
CREATE TABLE businesses (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name               text        NOT NULL,
    legal_name         text        NOT NULL DEFAULT '',
    -- Lead questions asked at sign-up (Notulen strategy 01).
    sells              text        NOT NULL DEFAULT '',
    team_size          text        NOT NULL DEFAULT '',
    revenue_band       text        NOT NULL DEFAULT '',
    -- Tax identity of the business itself.
    npwp               text        NOT NULL DEFAULT '',
    nitku              text        NOT NULL DEFAULT '',
    is_pkp             boolean     NOT NULL DEFAULT false,
    pkp_since          date,
    address            text        NOT NULL DEFAULT '',
    city               text        NOT NULL DEFAULT '',
    phone              text        NOT NULL DEFAULT '',
    email              text        NOT NULL DEFAULT '',
    logo_key           text        NOT NULL DEFAULT '',
    base_currency      text        NOT NULL DEFAULT 'IDR',
    fiscal_year_start  smallint    NOT NULL DEFAULT 1 CHECK (fiscal_year_start BETWEEN 1 AND 12),
    locale             text        NOT NULL DEFAULT 'id' CHECK (locale IN ('id','en')),
    -- Plans (PRO-2005). Pro is switched on by a Kugie admin for now.
    plan               text        NOT NULL DEFAULT 'free' CHECK (plan IN ('free','pro')),
    plan_until         date,
    custom_domain      text        NOT NULL DEFAULT '',
    sender_email       text        NOT NULL DEFAULT '',
    storage_used_bytes bigint      NOT NULL DEFAULT 0,
    -- Invoice look (Paper: Pengaturan G1).
    invoice_settings   jsonb       NOT NULL DEFAULT '{}'::jsonb,
    lock_date          date,       -- transactions on or before this date cannot change
    created_by         uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now()
);

-- Roles: owner and admin manage everything; accountant keeps the books;
-- staff create day-to-day documents; viewer reads. permissions overrides the
-- role default per module, e.g. {"sales":["view","create"]}.
CREATE TABLE memberships (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role        text        NOT NULL CHECK (role IN ('owner','admin','accountant','staff','viewer')),
    permissions jsonb,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (business_id, user_id)
);
CREATE INDEX memberships_user_idx ON memberships (user_id);

CREATE TABLE invites (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    email       citext      NOT NULL,
    role        text        NOT NULL CHECK (role IN ('admin','accountant','staff','viewer')),
    token_hash  bytea       NOT NULL UNIQUE,
    invited_by  uuid        REFERENCES users(id) ON DELETE SET NULL,
    expires_at  timestamptz NOT NULL,
    accepted_at timestamptz,
    revoked_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX invites_business_idx ON invites (business_id);

-- Audit trail for people and agents (Paper: Pengaturan G4).
CREATE TABLE audit_log (
    id          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    business_id uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    actor_type  text        NOT NULL CHECK (actor_type IN ('user','agent','system','import')),
    actor_id    uuid,
    actor_name  text        NOT NULL DEFAULT '',
    action      text        NOT NULL,
    entity      text        NOT NULL,
    entity_id   uuid,
    summary     text        NOT NULL DEFAULT '',
    changes     jsonb,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_business_idx ON audit_log (business_id, created_at DESC);
CREATE INDEX audit_log_entity_idx   ON audit_log (business_id, entity, entity_id);

CREATE TABLE idempotency_keys (
    business_id  uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    key          text        NOT NULL,
    request_hash text        NOT NULL,
    response     bytea       NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (business_id, key)
);

-- Document numbering, e.g. INV/2026/12/0001. One counter per business,
-- document type and period.
CREATE TABLE number_sequences (
    business_id uuid    NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    doc_type    text    NOT NULL,
    period      text    NOT NULL,
    last_value  integer NOT NULL DEFAULT 0,
    PRIMARY KEY (business_id, doc_type, period)
);

-- Uploaded files (receipts, statements, logos) in R2. Counts toward the plan's storage cap.
CREATE TABLE attachments (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id  uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    object_key   text        NOT NULL UNIQUE,
    file_name    text        NOT NULL,
    content_type text        NOT NULL,
    size_bytes   bigint      NOT NULL,
    entity       text        NOT NULL DEFAULT '',
    entity_id    uuid,
    uploaded_by  uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX attachments_entity_idx ON attachments (business_id, entity, entity_id);

-- +goose Down
DROP TABLE attachments;
DROP TABLE number_sequences;
DROP TABLE idempotency_keys;
DROP TABLE audit_log;
DROP TABLE invites;
DROP TABLE memberships;
DROP TABLE businesses;
DROP TABLE auth_tokens;
DROP TABLE sessions;
DROP TABLE users;
