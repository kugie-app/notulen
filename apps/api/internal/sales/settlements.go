package sales

import (
	"context"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Settlement is one thing that paid (or may pay) an invoice: a customer
// payment line, a down payment applied, a return credited to the invoice,
// or a pending "Saya sudah bayar" claim.
//
// ID is the document to open: the payment, the deposit (ApplicationID is
// the application itself), the return or the claim. Amount is what it
// cleared on the invoice (for a claim: what the customer says they paid).
// Withholding is the PPh the customer withheld on that payment line and
// WithholdingBase the base it was computed on, so a later payment can
// default its PPh base to what is left. State is posted or void (claims:
// pending).
type Settlement struct {
	Type            string     `json:"type"` // payment, deposit, return, claim
	ID              uuid.UUID  `json:"id"`
	ApplicationID   *uuid.UUID `json:"application_id,omitempty"`
	Number          string     `json:"number"`
	Date            datex.Date `json:"date"`
	Amount          money.D    `json:"amount"`
	Withholding     money.D    `json:"withholding"`
	WithholdingBase money.D    `json:"withholding_base"`
	State           string     `json:"state"`
}

// InvoiceSettlements lists an invoice's payments, applied down payments,
// returns (void ones included, flagged by State) and pending claims, oldest
// first.
func InvoiceSettlements(ctx context.Context, q dbx.Querier, invoiceID uuid.UUID) ([]Settlement, error) {
	rows, err := q.Query(ctx, `
		SELECT type, id, application_id, number, date, amount, withholding, withholding_base, state FROM (
		SELECT 'payment' AS type, p.id, NULL::uuid AS application_id, p.number, p.date, l.amount, l.withholding,
		       COALESCE((SELECT sum(w.base) FROM sales_withholdings w WHERE w.payment_line_id = l.id), 0) AS withholding_base, p.state, p.created_at
		  FROM sales_payment_lines l JOIN sales_payments p ON p.id = l.payment_id
		 WHERE l.business_id = $1 AND l.invoice_id = $2
		UNION ALL
		SELECT 'deposit', d.id, a.id, d.number, a.date, a.amount, 0, 0, a.state, a.created_at
		  FROM sales_deposit_applications a JOIN sales_deposits d ON d.id = a.deposit_id
		 WHERE a.business_id = $1 AND a.invoice_id = $2
		UNION ALL
		SELECT 'return', r.id, NULL, r.number, r.date, r.ar_amount, 0, 0, r.state, r.created_at
		  FROM sales_returns r WHERE r.business_id = $1 AND r.invoice_id = $2
		UNION ALL
		SELECT 'claim', c.id, NULL, '', c.paid_date, c.amount, 0, 0, c.status, c.created_at
		  FROM payment_claims c WHERE c.business_id = $1 AND c.invoice_id = $2 AND c.status = 'pending'
		) s ORDER BY date, created_at`,
		tenancy.From(ctx).ID, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Settlement{}
	for rows.Next() {
		var x Settlement
		if err := rows.Scan(&x.Type, &x.ID, &x.ApplicationID, &x.Number, &x.Date.Time, &x.Amount, &x.Withholding, &x.WithholdingBase, &x.State); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
