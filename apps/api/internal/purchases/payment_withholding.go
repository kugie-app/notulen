package purchases

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

type withheldKey struct{ bill, tax uuid.UUID }

// resolvePaymentWithholding fills in w (rate, base, amount, object code) for
// PPh of w.TaxID withheld when paymentID (Nil when new) pays the bill on
// date. For one tax, a bill is withheld on either when it is recorded or
// when it is paid, and never on more than its DPP over all payments. field
// prefixes the error keys.
func resolvePaymentWithholding(ctx context.Context, q dbx.Querier, billID, paymentID uuid.UUID, date time.Time, field string, w *Withholding) (sqlc.Tax, error) {
	b := tenancy.From(ctx)
	invalid := func(name, code string) error { return httpjson.Invalid(map[string]string{field + name: code}) }
	m, err := tax.Load(ctx, q, []uuid.UUID{w.TaxID}, date, field+"tax_id")
	if err != nil {
		return sqlc.Tax{}, err
	}
	t := m[w.TaxID]
	if tax.IsVAT(t.Kind) {
		return t, invalid("tax_id", "not_withholding_tax")
	}
	var limit, used money.D
	var opening, onBill, onThis bool
	if err := q.QueryRow(ctx, `SELECT CASE WHEN is_opening THEN total ELSE dpp END, is_opening FROM purchase_bills WHERE business_id = $1 AND id = $2`,
		b.ID, billID).Scan(&limit, &opening); err != nil {
		return t, err
	}
	if err := q.QueryRow(ctx, `SELECT COALESCE(bool_or(payment_id IS NULL), false), COALESCE(bool_or(payment_id = $4), false), COALESCE(sum(base), 0)
		FROM purchase_withholdings WHERE business_id = $1 AND bill_id = $2 AND tax_id = $3`, b.ID, billID, w.TaxID, paymentID).Scan(&onBill, &onThis, &used); err != nil {
		return t, err
	}
	if onBill {
		return t, invalid("tax_id", "already_withheld")
	}
	if onThis {
		return t, invalid("tax_id", "duplicate")
	}
	left := limit.Sub(used)
	w.Base = money.Round2(w.Base)
	switch {
	case w.Base.IsNegative():
		return t, invalid("base", "negative")
	case w.Base.IsZero() && opening:
		// An opening bill has no DPP, only what was still owed.
		return t, invalid("base", "required")
	case w.Base.IsZero():
		w.Base = left
	}
	if !w.Base.IsPositive() || w.Base.GreaterThan(left) {
		return t, invalid("base", "exceeds_bill_dpp")
	}
	w.Rate = t.Rate
	w.Amount = money.Floor0(money.Pct(w.Base, t.Rate))
	if !w.Amount.IsPositive() {
		return t, invalid("base", "must_be_positive")
	}
	w.BillID = billID
	w.Kind, w.ObjectCode, w.ObjectName = t.Kind, t.PphObjectCode, t.PphObjectName
	return t, nil
}

// withholdOnPayment records the PPh of p.Allocations[i], sets its Withheld
// and returns the credits to the PPh payable accounts. The bill row must be
// locked. Slip numbers left out of the request are taken from slips (an
// edited payment).
func withholdOnPayment(ctx context.Context, q dbx.Querier, p *Payment, i int, slips map[withheldKey]Withholding) ([]ledger.Line, error) {
	a := &p.Allocations[i]
	a.Withheld = money.Zero
	if a.Withholdings == nil {
		a.Withholdings = []Withholding{}
	}
	var lines []ledger.Line
	for j := range a.Withholdings {
		w := &a.Withholdings[j]
		t, err := resolvePaymentWithholding(ctx, q, a.BillID, p.ID, p.Date.Time, "allocations."+itoa(i)+".withholdings."+itoa(j)+".", w)
		if err != nil {
			return nil, err
		}
		w.PaymentID = &p.ID
		if old, ok := slips[withheldKey{a.BillID, w.TaxID}]; ok && w.SlipNumber == "" {
			w.SlipNumber, w.SlipDate = old.SlipNumber, old.SlipDate
		}
		if err := q.QueryRow(ctx, `
			INSERT INTO purchase_withholdings (business_id, bill_id, payment_id, supplier_id, date, tax_id, kind, object_code, object_name, rate, base, amount, slip_number, slip_date)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`, tenancy.From(ctx).ID, a.BillID, p.ID, p.SupplierID, p.Date.Time, w.TaxID, w.Kind,
			w.ObjectCode, w.ObjectName, w.Rate, w.Base, w.Amount, w.SlipNumber, w.SlipDate.Ptr()).Scan(&w.ID); err != nil {
			return nil, err
		}
		acct, err := tax.PurchaseAccount(ctx, q, t)
		if err != nil {
			return nil, err
		}
		a.Withheld = a.Withheld.Add(w.Amount)
		lines = append(lines, ledger.Cr(acct, w.Amount, "Pembayaran "+p.Number+" - "+p.SupplierName+" ("+t.Code+")").WithContact(&p.SupplierID))
	}
	return lines, nil
}

// dropPaymentWithholdings removes the PPh a payment withheld and returns the
// slips recorded on it, so saving the payment again keeps them.
func dropPaymentWithholdings(ctx context.Context, q dbx.Querier, paymentID uuid.UUID) (map[withheldKey]Withholding, error) {
	out := map[withheldKey]Withholding{}
	rows, err := q.Query(ctx, `DELETE FROM purchase_withholdings WHERE payment_id = $1 RETURNING bill_id, tax_id, slip_number, slip_date`, paymentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k withheldKey
		var w Withholding
		var slip *time.Time
		if err := rows.Scan(&k.bill, &k.tax, &w.SlipNumber, &slip); err != nil {
			return nil, err
		}
		if slip != nil {
			w.SlipDate = datex.Of(*slip)
		}
		out[k] = w
	}
	return out, rows.Err()
}

// checkPaymentWithholdings refuses an edit of a bill that no longer fits the
// PPh its payments withheld: the same tax on the bill as well, or a DPP
// below what they withheld on.
func checkPaymentWithholdings(ctx context.Context, q dbx.Querier, billID uuid.UUID, res tax.Result) error {
	rows, err := q.Query(ctx, `SELECT tax_id, sum(base) FROM purchase_withholdings WHERE bill_id = $1 AND payment_id IS NOT NULL GROUP BY tax_id`, billID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var base money.D
		if err := rows.Scan(&id, &base); err != nil {
			return err
		}
		if base.GreaterThan(res.DPP) {
			return httpjson.Conflict("withheld_on_payment", "a payment of this bill withheld PPh on more than the new amount; void or edit that payment first")
		}
		for _, t := range res.Taxes {
			if t.TaxID == id {
				return httpjson.Conflict("withheld_on_payment", "this PPh was already withheld when the bill was paid; void or edit that payment first")
			}
		}
	}
	return rows.Err()
}
