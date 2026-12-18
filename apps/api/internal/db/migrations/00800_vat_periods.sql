-- +goose Up
-- Monthly VAT worksheet (SPT Masa PPN, PRO-1998). A row exists once a
-- period has been closed (reported) at least once. While status is
-- 'reported' the period is tax-locked: documents carrying VAT dated in it
-- cannot be created, edited or voided (vat.CheckOpen and the ledger
-- reversal hook). Reopening keeps the row and its last snapshot.
CREATE TABLE vat_periods (
    id              uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id     uuid          NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    period          date          NOT NULL CHECK (extract(day FROM period) = 1),
    number          text          NOT NULL,
    status          text          NOT NULL DEFAULT 'open' CHECK (status IN ('open','reported')),
    output_dpp      numeric(20,2) NOT NULL DEFAULT 0,
    output_ppn      numeric(20,2) NOT NULL DEFAULT 0,
    output_ppnbm    numeric(20,2) NOT NULL DEFAULT 0,
    input_dpp       numeric(20,2) NOT NULL DEFAULT 0,
    input_ppn       numeric(20,2) NOT NULL DEFAULT 0,
    -- output PPN payable minus creditable input PPN: > 0 kurang bayar,
    -- < 0 lebih bayar.
    net_ppn         numeric(20,2) NOT NULL DEFAULT 0,
    snapshot        jsonb         NOT NULL DEFAULT '{}'::jsonb,
    reported_at     timestamptz,
    reported_by     uuid          REFERENCES users(id) ON DELETE SET NULL,
    reopened_at     timestamptz,
    reopened_by     uuid          REFERENCES users(id) ON DELETE SET NULL,
    created_at      timestamptz   NOT NULL DEFAULT now(),
    updated_at      timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (business_id, period),
    UNIQUE (business_id, number)
);

-- +goose Down
DROP TABLE vat_periods;
