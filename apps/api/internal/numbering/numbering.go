// Package numbering issues document numbers such as INV/2026/12/0001. Numbers
// are gap-free per business, document type and month because the counter is
// incremented inside the caller's transaction.
package numbering

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
)

// Prefixes for each document type. Businesses can't change them yet.
var Prefixes = map[string]string{
	"journal":          "JU",
	"sales_quote":      "SQ",
	"sales_order":      "SO",
	"delivery":         "DO",
	"sales_invoice":    "INV",
	"sales_payment":    "RCV",
	"sales_return":     "SR",
	"sales_deposit":    "SDP",
	"purchase_order":   "PO",
	"goods_receipt":    "GR",
	"purchase_bill":    "BILL",
	"purchase_payment": "PAY",
	"purchase_return":  "PR",
	"purchase_deposit": "PDP",
	"invoice_exchange": "TF",
	"expense":          "EXP",
	"bank_transfer":    "TRF",
	"bank_receive":     "BKM",
	"bank_spend":       "BKK",
	"stock_transfer":   "ST",
	"stock_count":      "SC",
	"stock_adjustment": "ADJ",
	"fixed_asset":      "FA",
	"withholding_slip": "BP",
	"vat_period":       "PPN",
}

// Next returns the next number for docType on date, e.g. "INV/2026/12/0007".
// q must be a transaction so the number is released if the document isn't saved.
func Next(ctx context.Context, q dbx.Querier, businessID uuid.UUID, docType string, date time.Time) (string, error) {
	prefix, ok := Prefixes[docType]
	if !ok {
		return "", fmt.Errorf("numbering: unknown doc type %q", docType)
	}
	period := date.Format("2006/01")
	var n int
	err := q.QueryRow(ctx, `
		INSERT INTO number_sequences (business_id, doc_type, period, last_value)
		VALUES ($1, $2, $3, 1)
		ON CONFLICT (business_id, doc_type, period)
		DO UPDATE SET last_value = number_sequences.last_value + 1
		RETURNING last_value`, businessID, docType, period).Scan(&n)
	if err != nil {
		return "", fmt.Errorf("numbering.Next: %w", err)
	}
	return fmt.Sprintf("%s/%s/%04d", prefix, period, n), nil
}
