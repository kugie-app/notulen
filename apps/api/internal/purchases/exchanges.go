package purchases

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// ExchangeBill is a bill handed over in an invoice exchange. Amount is the
// balance when it was handed over; Balance is the bill's balance now.
type ExchangeBill struct {
	BillID                uuid.UUID  `json:"bill_id"`
	Number                string     `json:"number"`
	SupplierInvoiceNumber string     `json:"supplier_invoice_number"`
	Date                  datex.Date `json:"date"`
	DueDate               datex.Date `json:"due_date"`
	Amount                money.D    `json:"amount"`
	Balance               money.D    `json:"balance"`
	Status                string     `json:"status"`
}

// Exchange is an invoice exchange (tukar faktur): the supplier bills we
// received on a date and when we plan to pay them. No ledger effect.
type Exchange struct {
	ID                 uuid.UUID      `json:"id"`
	Number             string         `json:"number"`
	Date               datex.Date     `json:"date"`
	SupplierID         uuid.UUID      `json:"supplier_id"`
	SupplierName       string         `json:"supplier_name"`
	PlannedPaymentDate datex.Date     `json:"planned_payment_date"`
	Total              money.D        `json:"total"`
	Status             string         `json:"status"`
	Memo               string         `json:"memo"`
	BillIDs            []uuid.UUID    `json:"bill_ids,omitempty"`
	Bills              []ExchangeBill `json:"bills"`
	AllPaid            bool           `json:"all_paid"`
}

var exchangeStatuses = map[string]bool{"open": true, "scheduled": true, "paid": true, "cancelled": true}

// SaveExchange creates (e.ID == Nil) or replaces an invoice exchange.
func SaveExchange(ctx context.Context, q dbx.Querier, e *Exchange) error {
	b := tenancy.From(ctx)
	f := map[string]string{}
	if e.Date.IsZero() {
		f["date"] = "required"
	}
	if len(e.BillIDs) == 0 {
		f["bill_ids"] = "required"
	}
	if e.Status == "" {
		e.Status = "open"
	}
	if !exchangeStatuses[e.Status] {
		f["status"] = "invalid"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	sup, err := supplier(ctx, q, e.SupplierID)
	if err != nil {
		return err
	}
	e.SupplierName = sup.Name
	action := "create"
	if e.ID == uuid.Nil {
		if e.Number, err = numbering.Next(ctx, q, b.ID, SourceExchange, e.Date.Time); err != nil {
			return err
		}
		if err := q.QueryRow(ctx, `INSERT INTO invoice_exchanges (business_id, number, date, supplier_id) VALUES ($1,$2,$3,$4) RETURNING id`,
			b.ID, e.Number, e.Date.Time, e.SupplierID).Scan(&e.ID); err != nil {
			return err
		}
	} else {
		action = "update"
		if err := q.QueryRow(ctx, `SELECT number FROM invoice_exchanges WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, e.ID).Scan(&e.Number); err != nil {
			return httpjson.ErrNotFound
		}
		if _, err := q.Exec(ctx, `DELETE FROM invoice_exchange_bills WHERE exchange_id = $1`, e.ID); err != nil {
			return err
		}
	}
	e.Total = money.Zero
	seen := map[uuid.UUID]bool{}
	for i, id := range e.BillIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		var bsup uuid.UUID
		var status string
		var balance money.D
		if err := q.QueryRow(ctx, `SELECT supplier_id, status, balance FROM purchase_bills WHERE business_id = $1 AND id = $2`, b.ID, id).Scan(&bsup, &status, &balance); err != nil {
			return httpjson.Invalid(map[string]string{"bill_ids." + itoa(i): "not_found"})
		}
		if bsup != e.SupplierID {
			return httpjson.Invalid(map[string]string{"bill_ids." + itoa(i): "other_supplier"})
		}
		if status == "void" {
			return httpjson.Invalid(map[string]string{"bill_ids." + itoa(i): "bill_void"})
		}
		if _, err := q.Exec(ctx, `INSERT INTO invoice_exchange_bills (exchange_id, business_id, bill_id, amount) VALUES ($1,$2,$3,$4)`, e.ID, b.ID, id, balance); err != nil {
			return err
		}
		e.Total = e.Total.Add(balance)
	}
	if _, err := q.Exec(ctx, `UPDATE invoice_exchanges SET date=$3, supplier_id=$4, planned_payment_date=$5, total=$6, status=$7, memo=$8, updated_at=now()
		WHERE business_id=$1 AND id=$2`, b.ID, e.ID, e.Date.Time, e.SupplierID, e.PlannedPaymentDate.Ptr(), e.Total, e.Status, e.Memo); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: SourceExchange, EntityID: e.ID, Summary: e.Number + " Rp" + e.Total.StringFixed(0)})
}

// SetExchangeStatus updates the status and planned payment date.
func SetExchangeStatus(ctx context.Context, q dbx.Querier, id uuid.UUID, status string, planned datex.Date) error {
	if !exchangeStatuses[status] {
		return httpjson.Invalid(map[string]string{"status": "invalid"})
	}
	var number string
	err := q.QueryRow(ctx, `UPDATE invoice_exchanges SET status = $3, planned_payment_date = COALESCE($4, planned_payment_date), updated_at = now()
		WHERE business_id = $1 AND id = $2 RETURNING number`, tenancy.From(ctx).ID, id, status, planned.Ptr()).Scan(&number)
	if dbx.IsNoRows(err) {
		return httpjson.ErrNotFound
	}
	if err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: SourceExchange, EntityID: id, Summary: number + " " + status})
}

// DeleteExchange removes an invoice exchange.
func DeleteExchange(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	var number string
	err := q.QueryRow(ctx, `DELETE FROM invoice_exchanges WHERE business_id = $1 AND id = $2 RETURNING number`, tenancy.From(ctx).ID, id).Scan(&number)
	if dbx.IsNoRows(err) {
		return httpjson.ErrNotFound
	}
	if err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "delete", Entity: SourceExchange, EntityID: id, Summary: number})
}

// GetExchange loads an invoice exchange with its bills' current balances.
func GetExchange(ctx context.Context, q dbx.Querier, id uuid.UUID) (Exchange, error) {
	e := Exchange{ID: id, Bills: []ExchangeBill{}}
	var planned *time.Time
	err := q.QueryRow(ctx, `SELECT x.number, x.date, x.supplier_id, c.name, x.planned_payment_date, x.total, x.status, x.memo
		FROM invoice_exchanges x JOIN contacts c ON c.id = x.supplier_id WHERE x.business_id = $1 AND x.id = $2`, tenancy.From(ctx).ID, id).
		Scan(&e.Number, &e.Date.Time, &e.SupplierID, &e.SupplierName, &planned, &e.Total, &e.Status, &e.Memo)
	if dbx.IsNoRows(err) {
		return e, httpjson.ErrNotFound
	}
	if err != nil {
		return e, err
	}
	if planned != nil {
		e.PlannedPaymentDate = datex.Of(*planned)
	}
	rows, err := q.Query(ctx, `SELECT b.id, b.number, b.supplier_invoice_number, b.date, b.due_date, x.amount, b.balance, b.status
		FROM invoice_exchange_bills x JOIN purchase_bills b ON b.id = x.bill_id WHERE x.exchange_id = $1 ORDER BY b.date, b.number`, id)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	e.AllPaid = true
	for rows.Next() {
		var x ExchangeBill
		if err := rows.Scan(&x.BillID, &x.Number, &x.SupplierInvoiceNumber, &x.Date.Time, &x.DueDate.Time, &x.Amount, &x.Balance, &x.Status); err != nil {
			return e, err
		}
		if x.Status != "paid" && x.Status != "void" {
			e.AllPaid = false
		}
		e.Bills = append(e.Bills, x)
	}
	return e, rows.Err()
}
