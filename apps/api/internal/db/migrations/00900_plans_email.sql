-- +goose Up
-- Plans (PRO-2005) and the customer email log (PRO-2007).

-- Pro "email from your domain": sender_email is only used as From once a
-- Kugie admin has confirmed the domain is verified with the mail provider.
ALTER TABLE businesses ADD COLUMN sender_domain_verified boolean NOT NULL DEFAULT false;
-- The plan_until date the owner was last reminded about, so the 7-day
-- reminder goes out once per expiry date.
ALTER TABLE businesses ADD COLUMN plan_reminder_for date;

-- Every customer-facing email (invoices, reminders, receipts, statements).
-- Account emails (verify, magic link, reset, invite) are never logged here and
-- never count toward the sending limit.
CREATE TABLE email_log (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id         uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    kind                text        NOT NULL,              -- invoice, reminder, receipt, statement, ...
    entity              text        NOT NULL DEFAULT '',
    entity_id           uuid,
    to_addresses        text[]      NOT NULL,
    cc_addresses        text[]      NOT NULL DEFAULT '{}',
    from_address        text        NOT NULL DEFAULT '',
    subject             text        NOT NULL,
    status              text        NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','sent','failed')),
    provider_message_id text        NOT NULL DEFAULT '',
    error               text        NOT NULL DEFAULT '',
    created_by          uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    sent_at             timestamptz
);
CREATE INDEX email_log_business_idx ON email_log (business_id, created_at DESC);
CREATE INDEX email_log_entity_idx   ON email_log (business_id, entity, entity_id);

-- +goose Down
DROP TABLE email_log;
ALTER TABLE businesses DROP COLUMN plan_reminder_for;
ALTER TABLE businesses DROP COLUMN sender_domain_verified;
