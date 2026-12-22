// Package purchases is the procure-to-pay cycle (PRO-2001) with the input
// VAT and withholding side of tax (PRO-1995):
//
//	purchase order -> goods receipt -> bill -> payment
//
// plus supplier down payments, returns to supplier (debit notes) and invoice
// exchange (tukar faktur).
//
// # Postings
//
//   - Goods receipt: stock in at the order's cost (DPP + PPnBM per unit,
//     without creditable PPN): Dr inventory / Cr goods received not invoiced
//     (mapping "grni").
//   - Bill: lines against a receipt Dr GRNI for the receipt value of the
//     billed quantity. A different bill price leaves a difference that goes
//     to the item's cost of goods sold account (a purchase price variance):
//     stock already received keeps its receipt cost, so the stock valuation
//     always equals the inventory account and nothing has to be re-costed.
//     Stocked items billed without a receipt are received at bill time at
//     the bill cost (Dr inventory). Non-stock items and services debit the
//     item's expense account, account lines debit the chosen account, and
//     asset lines debit the asset category's account and register a fixed
//     asset (acquisition mode "paid_elsewhere", so the asset module posts
//     nothing more). Creditable PPN goes to the tax's purchase account
//     (PPN masukan); non-creditable PPN is part of each line's cost. PPh we
//     withhold is credited to the tax's purchase account (PPh payable) and
//     AP is the total less the withholding.
//   - Payment: Dr AP per bill (amount + discount + PPh withheld now), Cr
//     purchase_discount, Cr the PPh payable accounts, Cr
//     the cash/bank account, or giro_payable for giro and cheque until the
//     giro is cleared. Bank charges Dr bank_charges / Cr the bank. Any amount
//     not allocated to bills becomes a supplier down payment (Dr
//     purchase_deposit).
//   - Down payment: Dr purchase_deposit / Cr cash or bank; applying it to a
//     bill posts Dr AP / Cr purchase_deposit.
//   - Return: stock out at its current cost, Dr AP (up to the bill's open
//     balance, the rest Dr purchase_deposit as a supplier credit) / Cr
//     inventory / Cr PPN masukan; the gap between the billed cost and the
//     issued cost goes to cost of goods sold.
//   - Invoice exchange: no ledger effect.
package purchases

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/contacts"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/shapes"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Source types (journal source_type and stock move source_type) and
// document types for numbering.
const (
	SourceOrder              = "purchase_order"
	SourceReceipt            = "goods_receipt"
	SourceBill               = "purchase_bill"
	SourcePayment            = "purchase_payment"
	SourceGiroClearing       = "purchase_giro_clearing"
	SourceDeposit            = "purchase_deposit"
	SourceDepositApplication = "purchase_deposit_application"
	SourceReturn             = "purchase_return"
	SourceExchange           = "invoice_exchange"
)

// Line types on bills and orders.
const (
	LineItem    = "item"
	LineAccount = "account"
	LineAsset   = "asset"
)

func init() {
	app.Register(app.Module{Name: "purchases", Mount: Mount})
	app.SyncTable("purchase_orders", "goods_receipts", "purchase_bills", "purchase_payments")
	for _, t := range []string{"purchase_orders", "goods_receipts", "purchase_bills", "purchase_payments"} {
		shapes.TableModule[t] = tenancy.ModPurchases
	}
}

var (
	errVoid    = httpjson.Conflict("document_void", "this document is void")
	errNotOpen = func(field string) error { return httpjson.Invalid(map[string]string{field: "not_found"}) }
)

// supplier loads a contact of the business for a purchase document.
func supplier(ctx context.Context, q dbx.Querier, id uuid.UUID) (sqlc.Contact, error) {
	if id == uuid.Nil {
		return sqlc.Contact{}, httpjson.Invalid(map[string]string{"supplier_id": "required"})
	}
	c, err := contacts.Get(ctx, q, tenancy.From(ctx).ID, id)
	if err != nil {
		if err == httpjson.ErrNotFound {
			return c, errNotOpen("supplier_id")
		}
		return c, err
	}
	return c, nil
}

// apAccount is the supplier's payable account override, else the ap mapping.
func apAccount(ctx context.Context, q dbx.Querier, c sqlc.Contact) (uuid.UUID, error) {
	if c.ApAccountID != nil {
		return *c.ApAccountID, nil
	}
	return ledger.Mapped(ctx, q, "ap")
}

// postableAccount checks an account of the business can take postings.
func postableAccount(ctx context.Context, q dbx.Querier, id uuid.UUID, field string, categories ...string) (sqlc.Account, error) {
	a, err := sqlc.New(q).GetAccount(ctx, sqlc.GetAccountParams{BusinessID: tenancy.From(ctx).ID, ID: id})
	if err != nil || a.IsHeader || a.IsArchived {
		return a, httpjson.Invalid(map[string]string{field: "invalid_account"})
	}
	if len(categories) > 0 {
		ok := false
		for _, c := range categories {
			ok = ok || a.Category == c
		}
		if !ok {
			return a, httpjson.Invalid(map[string]string{field: "invalid_account"})
		}
	}
	return a, nil
}

// cashAccount checks a cash/bank (or credit card) account to pay from.
func cashAccount(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	if id == uuid.Nil {
		return httpjson.Invalid(map[string]string{"account_id": "required"})
	}
	_, err := postableAccount(ctx, q, id, "account_id", "cash_bank", "credit_card")
	return err
}

// --- tax calculation shared by orders and bills ---

// taxLine is what tax resolution needs from a document line.
type taxLine struct {
	Qty        money.D
	UnitPrice  money.D
	Discount   tax.Discount
	TaxIDs     *[]uuid.UUID
	TaxGroupID *uuid.UUID
}

// calculate resolves each line's taxes (expanding a tax group into TaxIDs)
// and runs tax.Calculate. It returns the result and the tax rows by id.
func calculate(ctx context.Context, q dbx.Querier, date time.Time, pricesIncl bool, code string, disc tax.Discount, lines []taxLine) (tax.Result, map[uuid.UUID]sqlc.Tax, error) {
	all := []uuid.UUID{}
	seen := map[uuid.UUID]bool{}
	for i, l := range lines {
		if l.TaxGroupID != nil {
			ids, err := tax.GroupTaxIDs(ctx, q, *l.TaxGroupID)
			if err != nil {
				return tax.Result{}, nil, httpjson.Invalid(map[string]string{fmt.Sprintf("lines.%d.tax_group_id", i): "not_found"})
			}
			*l.TaxIDs = ids
		}
		if *l.TaxIDs == nil {
			*l.TaxIDs = []uuid.UUID{}
		}
		for _, id := range *l.TaxIDs {
			if !seen[id] {
				seen[id] = true
				all = append(all, id)
			}
		}
	}
	rows, err := tax.Load(ctx, q, all, date, "tax_ids")
	if err != nil {
		return tax.Result{}, nil, err
	}
	in := tax.Input{PricesIncludeTax: pricesIncl, TransactionCode: code, Discount: disc, Lines: make([]tax.LineInput, len(lines))}
	for i, l := range lines {
		rates := make([]tax.Rate, 0, len(*l.TaxIDs))
		for _, id := range *l.TaxIDs {
			rates = append(rates, tax.RateOf(rows[id]))
		}
		in.Lines[i] = tax.LineInput{Qty: l.Qty, UnitPrice: l.UnitPrice, Discount: l.Discount, Taxes: rates}
	}
	if err := tax.Validate(in); err != nil {
		if ie, ok := err.(*tax.InputError); ok {
			return tax.Result{}, nil, httpjson.Invalid(map[string]string{ie.Field: ie.Code})
		}
		return tax.Result{}, nil, err
	}
	return tax.Calculate(in), rows, nil
}

// ppnTax returns the line's PPN tax row, if any.
func ppnTax(ids []uuid.UUID, rows map[uuid.UUID]sqlc.Tax) (sqlc.Tax, bool) {
	for _, id := range ids {
		if t, ok := rows[id]; ok && t.Kind == tax.KindPPN && !t.IsWithholding {
			return t, true
		}
	}
	return sqlc.Tax{}, false
}

// loadTaxRows loads tax rows by id without an effective-date check.
func loadTaxRows(ctx context.Context, q dbx.Querier, ids []uuid.UUID) (map[uuid.UUID]sqlc.Tax, error) {
	return tax.Load(ctx, q, ids, time.Time{}, "tax_ids")
}

func lineField(i int, f string) string { return fmt.Sprintf("lines.%d.%s", i, f) }
