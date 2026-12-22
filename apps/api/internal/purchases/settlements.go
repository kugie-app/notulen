package purchases

import (
	"context"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Settlement is one thing that settled a bill: a payment allocation, a down
// payment applied, or a return credited to the bill.
//
// ID is the document to open (payment, deposit or return); ApplicationID
// is the deposit application (to remove it). Amount is what it cleared on
// the bill, including the early-payment Discount and the PPh Withheld for a
// payment. State is
// posted or void (void payments and returns stay listed, flagged).
type Settlement struct {
	Type          string     `json:"type"` // payment, deposit, return
	ID            uuid.UUID  `json:"id"`
	ApplicationID *uuid.UUID `json:"application_id,omitempty"`
	Number        string     `json:"number"`
	Date          datex.Date `json:"date"`
	Amount        money.D    `json:"amount"`
	Discount      money.D    `json:"discount"`
	Withheld      money.D    `json:"withheld"`
	State         string     `json:"state"`
}

// BillSettlements lists what settled a bill, oldest first.
func BillSettlements(ctx context.Context, q dbx.Querier, billID uuid.UUID) ([]Settlement, error) {
	rows, err := q.Query(ctx, `
		SELECT type, id, application_id, number, date, amount, discount, withheld, state FROM (
		SELECT 'payment' AS type, p.id, NULL::uuid AS application_id, p.number, p.date, a.amount + a.discount + a.withheld AS amount, a.discount, a.withheld,
		       CASE WHEN p.status = 'void' THEN 'void' ELSE 'posted' END AS state, p.created_at
		  FROM purchase_payment_allocations a JOIN purchase_payments p ON p.id = a.payment_id
		 WHERE a.business_id = $1 AND a.bill_id = $2
		UNION ALL
		SELECT 'deposit', d.id, a.id, d.number, a.date, a.amount, 0, 0, 'posted', a.created_at
		  FROM purchase_deposit_applications a JOIN purchase_deposits d ON d.id = a.deposit_id
		 WHERE a.business_id = $1 AND a.bill_id = $2
		UNION ALL
		SELECT 'return', r.id, NULL, r.number, r.date, r.applied_to_bill, 0, 0, CASE WHEN r.status = 'void' THEN 'void' ELSE 'posted' END, r.created_at
		  FROM purchase_returns r WHERE r.business_id = $1 AND r.bill_id = $2
		) s ORDER BY date, created_at`, tenancy.From(ctx).ID, billID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Settlement{}
	for rows.Next() {
		var x Settlement
		if err := rows.Scan(&x.Type, &x.ID, &x.ApplicationID, &x.Number, &x.Date.Time, &x.Amount, &x.Discount, &x.Withheld, &x.State); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
