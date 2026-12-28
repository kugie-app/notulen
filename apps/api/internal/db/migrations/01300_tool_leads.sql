-- +goose Up
-- People who used a free document tool on the marketing site. Not tied to a
-- business and never synced to the browser. What they typed into a document is
-- never stored here.
CREATE TABLE tool_leads (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    email             citext      NOT NULL UNIQUE,          -- lower-cased and trimmed
    company           text        NOT NULL,
    first_tool        text        NOT NULL,
    -- The latest marketing opt-in. A later visit without the box ticked leaves
    -- it alone; unsubscribed_at says it no longer applies.
    marketing         boolean     NOT NULL DEFAULT false,
    marketing_version text        NOT NULL DEFAULT '',      -- version of the text they agreed to
    marketing_at      timestamptz,
    unsubscribed_at   timestamptz,
    email_refused_at  timestamptz,                          -- the mail provider refused the address
    converted_user_id uuid        REFERENCES users(id) ON DELETE SET NULL,
    converted_at      timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    last_contact_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tool_leads_created_idx      ON tool_leads (created_at DESC);
CREATE INDEX tool_leads_last_contact_idx ON tool_leads (last_contact_at);

CREATE TABLE tool_lead_downloads (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    lead_id    uuid        NOT NULL REFERENCES tool_leads(id) ON DELETE CASCADE,
    tool       text        NOT NULL CHECK (tool IN ('invoice','kwitansi','surat_jalan','rab','slip_gaji')),
    variant    text        NOT NULL DEFAULT '',
    format     text        NOT NULL CHECK (format IN ('pdf','xlsx','template')),
    emailed    boolean     NOT NULL DEFAULT false,          -- counts toward the daily limit per address
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tool_lead_downloads_lead_idx ON tool_lead_downloads (lead_id, created_at);

-- +goose Down
DROP TABLE tool_lead_downloads;
DROP TABLE tool_leads;
