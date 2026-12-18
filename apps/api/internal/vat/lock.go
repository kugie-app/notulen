package vat

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// LockedSources are the journal source types whose entries can carry VAT,
// with a query telling whether a document ($1) does. Their entries dated in
// a reported VAT period cannot be reversed (so the document cannot be
// edited or voided) until the period is reopened.
var LockedSources = map[string]string{
	"sales_invoice":   `SELECT ppn <> 0 OR ppnbm <> 0 FROM sales_invoices WHERE id = $1`,
	"sales_return":    `SELECT ppn <> 0 OR ppnbm <> 0 FROM sales_returns WHERE id = $1`,
	"purchase_bill":   `SELECT ppn <> 0 OR ppnbm <> 0 FROM purchase_bills WHERE id = $1`,
	"purchase_return": `SELECT ppn <> 0 FROM purchase_returns WHERE id = $1`,
	"expense":         `SELECT ppn <> 0 FROM expenses WHERE id = $1`,
}

func init() {
	ledger.OnReverse(reverseHook)
}

// MonthOf returns the first day of date's month (UTC).
func MonthOf(date time.Time) time.Time {
	return time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// IsClosed reports whether the VAT period containing date is reported
// (tax-locked) for the business in ctx.
func IsClosed(ctx context.Context, q dbx.Querier, date time.Time) (bool, error) {
	b, ok := tenancy.Lookup(ctx)
	if !ok {
		return false, nil
	}
	var closed bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM vat_periods WHERE business_id = $1 AND period = $2 AND status = 'reported')`,
		b.ID, MonthOf(date)).Scan(&closed)
	return closed, err
}

// ErrClosed is the 409 returned for a change dated in a reported VAT period.
func ErrClosed() error {
	return httpjson.Conflict("vat_period_closed", "this date is in a VAT period that was already reported; reopen the period first")
}

// CheckOpen rejects a VAT-bearing document dated in a reported VAT period.
// Sales invoices and returns, purchase bills and returns, and expenses call
// it on save with the document's (new) date; the old date is covered by the
// ledger reversal hook.
func CheckOpen(ctx context.Context, q dbx.Querier, date time.Time) error {
	closed, err := IsClosed(ctx, q, date)
	if err != nil {
		return err
	}
	if closed {
		return ErrClosed()
	}
	return nil
}

// reverseHook refuses to reverse a VAT-bearing entry dated in a reported period.
func reverseHook(ctx context.Context, q dbx.Querier, entryID uuid.UUID) error {
	var date time.Time
	var src string
	var srcID *uuid.UUID
	if err := q.QueryRow(ctx, `SELECT date, source_type, source_id FROM journal_entries WHERE id = $1`, entryID).Scan(&date, &src, &srcID); err != nil {
		return err
	}
	sql, ok := LockedSources[src]
	if !ok || srcID == nil {
		return nil
	}
	closed, err := IsClosed(ctx, q, date)
	if err != nil || !closed {
		return err
	}
	var has bool
	if err := q.QueryRow(ctx, sql, *srcID).Scan(&has); err != nil && !dbx.IsNoRows(err) {
		return err
	}
	if has {
		return ErrClosed()
	}
	return nil
}
