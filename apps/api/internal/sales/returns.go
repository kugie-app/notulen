package sales

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/inventory"
	"github.com/kugie-app/notulen/apps/api/internal/items"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/vat"
)

// ReturnLine picks an invoice line and the quantity returned.
type ReturnLine struct {
	InvoiceLineID uuid.UUID `json:"invoice_line_id"`
	Qty           money.D   `json:"qty"`
	// Restock (default true) puts stocked goods back at their original cost.
	Restock *bool `json:"restock"`
}

// Return is a sales return / credit note against one invoice. Amounts are
// the invoice line's DPP, PPN and PPnBM prorated by quantity (exact for a
// full return). The credit first reduces the invoice balance; any rest is
// refunded from RefundAccountID or kept as customer credit.
type Return struct {
	ID              uuid.UUID    `json:"id"`
	Number          string       `json:"number"`
	Date            datex.Date   `json:"date"`
	InvoiceID       uuid.UUID    `json:"invoice_id"`
	InvoiceNumber   string       `json:"invoice_number"`
	ContactID       uuid.UUID    `json:"contact_id"`
	ContactName     string       `json:"contact_name"`
	WarehouseID     *uuid.UUID   `json:"warehouse_id"`
	Reason          string       `json:"reason"`
	RefundAccountID *uuid.UUID   `json:"refund_account_id"`
	DPP             money.D      `json:"dpp"`
	PPN             money.D      `json:"ppn"`
	PPnBM           money.D      `json:"ppnbm"`
	Total           money.D      `json:"total"`
	ARAmount        money.D      `json:"ar_amount"`
	RefundAmount    money.D      `json:"refund_amount"`
	CreditAmount    money.D      `json:"credit_amount"`
	State           string       `json:"state"`
	Items           []ReturnLine `json:"items,omitempty"` // request
	Lines           []Line       `json:"lines"`
}

// originalUnitCost is the cost per base unit at which an invoice line's
// goods left stock (through the invoice or its delivery).
func originalUnitCost(ctx context.Context, q dbx.Querier, invoiceID uuid.UUID, l Line) (money.D, money.D, error) {
	b := tenancy.From(ctx)
	srcType, lineID := SourceInvoice, l.ID
	if l.DeliveryLineID != nil {
		srcType, lineID = SourceDelivery, *l.DeliveryLineID
	}
	var qty, cost money.D
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(qty_out), 0), COALESCE(sum(total_cost), 0) FROM stock_moves
		WHERE business_id = $1 AND source_type = $2 AND source_line_id = $3`, b.ID, srcType, lineID).Scan(&qty, &cost)
	return qty, cost, err
}

func prorate(v, part, whole money.D) money.D {
	if part.Equal(whole) || whole.IsZero() {
		return v
	}
	return money.Round2(v.Mul(part).Div(whole))
}

// CreateReturn records a return against a posted invoice.
func CreateReturn(ctx context.Context, q dbx.Querier, x *Return) error {
	f := map[string]string{}
	if x.Date.IsZero() {
		f["date"] = "required"
	}
	if x.InvoiceID == uuid.Nil {
		f["invoice_id"] = "required"
	}
	if len(x.Items) == 0 {
		f["items"] = "required"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, x.Date.Time); err != nil {
		return err
	}
	if err := vat.CheckOpen(ctx, q, x.Date.Time); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	if _, err := q.Exec(ctx, `SELECT 1 FROM sales_invoices WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, x.InvoiceID); err != nil {
		return err
	}
	inv, err := GetInvoice(ctx, q, x.InvoiceID)
	if err != nil {
		return httpjson.Invalid(map[string]string{"invoice_id": "not_found"})
	}
	if inv.State != "posted" {
		return httpjson.Invalid(map[string]string{"invoice_id": "not_posted"})
	}
	if x.Date.Before(inv.Date.Time) {
		return httpjson.Invalid(map[string]string{"date": "before_invoice"})
	}
	if err := inv.loadContact(ctx, q); err != nil {
		return err
	}
	if x.RefundAccountID != nil {
		if err := checkAccount(ctx, q, *x.RefundAccountID, "refund_account_id", true); err != nil {
			return err
		}
	}
	if err := checkRefs(ctx, q, nil, x.WarehouseID); err != nil {
		return err
	}
	x.ContactID, x.ContactName, x.InvoiceNumber = inv.ContactID, inv.ContactName, inv.Number
	byID := map[uuid.UUID]Line{}
	ids := []uuid.UUID{}
	for _, l := range inv.Lines {
		byID[l.ID] = l
		ids = append(ids, l.ID)
	}
	returned, err := invoiceReturned.used(ctx, q, ids, uuid.Nil)
	if err != nil {
		return err
	}
	if x.Number, err = numbering.Next(ctx, q, b.ID, "sales_return", x.Date.Time); err != nil {
		return err
	}
	var createdBy *uuid.UUID
	if b.UserID != uuid.Nil {
		createdBy = &b.UserID
	}
	if err := q.QueryRow(ctx, `INSERT INTO sales_returns (business_id, number, date, contact_id, invoice_id, warehouse_id, reason, refund_account_id, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, b.ID, x.Number, x.Date.Time, x.ContactID, x.InvoiceID, x.WarehouseID, x.Reason, x.RefundAccountID, createdBy).Scan(&x.ID); err != nil {
		return err
	}
	desc := x.Number + " " + x.ContactName
	cid := x.ContactID
	notCollected := inv.TransactionCode == "07" || inv.TransactionCode == "08"
	x.DPP, x.PPN, x.PPnBM = money.Zero, money.Zero, money.Zero
	var gl []ledger.Line
	taxCr := map[uuid.UUID]money.D{} // tax id -> amount reversed
	x.Lines = nil
	for i, it := range x.Items {
		fld := fmt.Sprintf("items.%d.", i)
		src, ok := byID[it.InvoiceLineID]
		if !ok {
			return httpjson.Invalid(map[string]string{fld + "invoice_line_id": "not_found"})
		}
		left := src.Qty.Sub(returned[src.ID])
		if !it.Qty.IsPositive() || it.Qty.GreaterThan(left) {
			return httpjson.Invalid(map[string]string{fld + "qty": "exceeds_remaining"})
		}
		returned[src.ID] = returned[src.ID].Add(it.Qty)
		// What is left after this return, prorated from the whole line, so
		// several partial returns add up to the line exactly.
		full := func(v money.D) money.D {
			after := prorate(v, left.Sub(it.Qty), src.Qty)
			before := prorate(v, left, src.Qty)
			return before.Sub(after)
		}
		l := Line{ID: uuid.New(), ItemID: src.ItemID, Description: src.Description, Qty: it.Qty, UnitID: src.UnitID,
			BaseQty: prorate(src.BaseQty, it.Qty, src.Qty), UnitPrice: src.UnitPrice, TaxIDs: src.TaxIDs, AccountID: src.AccountID,
			Gross: full(src.Gross), LineDiscount: full(src.LineDiscount), DocDiscount: full(src.DocDiscount), Net: full(src.Net),
			DPP: full(src.DPP), OtherDPP: full(src.OtherDPP), PPN: full(src.PPN), PPnBM: full(src.PPnBM), InvoiceLineID: &src.ID, Taxes: []tax.TaxAmount{}}
		for _, t := range src.Taxes {
			t.Base, t.OtherBase, t.Amount = full(t.Base), full(t.OtherBase), full(t.Amount)
			l.Taxes = append(l.Taxes, t)
			if !t.IsWithholding && !t.Amount.IsZero() && !(t.Kind == tax.KindPPN && notCollected) {
				taxCr[t.TaxID] = taxCr[t.TaxID].Add(t.Amount)
			}
		}
		if notCollected {
			l.Total = l.DPP.Add(l.PPnBM)
		} else {
			l.Total = l.DPP.Add(l.PPN).Add(l.PPnBM)
		}
		x.DPP, x.PPN, x.PPnBM = x.DPP.Add(l.DPP), x.PPN.Add(l.PPN), x.PPnBM.Add(l.PPnBM)
		// Restock at the original cost.
		if src.ItemID != nil && (it.Restock == nil || *it.Restock) {
			item, err := items.Get(ctx, q, *src.ItemID)
			if err != nil {
				return err
			}
			if items.IsStocked(item) {
				outQty, outCost, err := originalUnitCost(ctx, q, inv.ID, src)
				if err != nil {
					return err
				}
				if outQty.IsPositive() {
					cost := prorate(outCost, l.BaseQty, outQty)
					wh, err := warehouseFor(ctx, q, x.WarehouseID, src.WarehouseID)
					if err != nil {
						return err
					}
					l.WarehouseID = &wh
					lineID := l.ID
					if err := inventory.Receive(ctx, q, inventory.ReceiveInput{ItemID: item.ID, WarehouseID: wh, Date: x.Date.Time, Qty: l.BaseQty,
						TotalCost: cost, UnitCost: outCost.DivRound(outQty, 4),
						Source: inventory.Source{SourceType: SourceReturn, SourceID: x.ID, SourceLineID: &lineID, SourceNumber: x.Number}}); err != nil {
						return err
					}
					l.Cost = cost
					invAcct, err := items.InventoryAccount(ctx, q, item)
					if err != nil {
						return err
					}
					cogs, err := items.COGSAccount(ctx, q, item)
					if err != nil {
						return err
					}
					gl = append(gl, ledger.Dr(invAcct, cost, desc), ledger.Cr(cogs, cost, desc))
				}
			}
		}
		x.Lines = append(x.Lines, l)
	}
	if notCollected {
		x.Total = x.DPP.Add(x.PPnBM)
	} else {
		x.Total = x.DPP.Add(x.PPN).Add(x.PPnBM)
	}
	retAcct, err := ledger.Mapped(ctx, q, "sales_return")
	if err != nil {
		return err
	}
	gl = append(gl, ledger.Dr(retAcct, x.DPP, desc))
	var taxIDs []uuid.UUID
	for id := range taxCr {
		taxIDs = append(taxIDs, id)
	}
	taxRows, err := tax.Load(ctx, q, taxIDs, time.Time{}, "tax_ids")
	if err != nil {
		return err
	}
	for id, amt := range taxCr {
		acct, err := tax.SalesAccount(ctx, q, taxRows[id])
		if err != nil {
			return err
		}
		gl = append(gl, ledger.Dr(acct, amt, desc))
	}
	// Credit side: invoice balance first, then refund or customer credit.
	x.ARAmount = decimal.Min(x.Total, inv.Balance)
	if x.ARAmount.IsNegative() {
		x.ARAmount = money.Zero
	}
	rest := x.Total.Sub(x.ARAmount)
	ar, err := arAccount(ctx, q, inv.contact.ArAccountID)
	if err != nil {
		return err
	}
	gl = append(gl, ledger.Cr(ar, x.ARAmount, desc).WithContact(&cid))
	x.RefundAmount, x.CreditAmount = money.Zero, money.Zero
	if rest.IsPositive() {
		if x.RefundAccountID != nil {
			x.RefundAmount = rest
			gl = append(gl, ledger.Cr(*x.RefundAccountID, rest, desc))
		} else {
			x.CreditAmount = rest
			dep, err := ledger.Mapped(ctx, q, "sales_deposit")
			if err != nil {
				return err
			}
			gl = append(gl, ledger.Cr(dep, rest, desc).WithContact(&cid))
			if _, err := insertDeposit(ctx, q, x.Date.Time, x.ContactID, nil, nil, &x.ID, rest, "Kredit retur "+x.Number); err != nil {
				return err
			}
		}
	}
	if _, err := q.Exec(ctx, `UPDATE sales_returns SET dpp=$2, ppn=$3, ppnbm=$4, total=$5, ar_amount=$6, refund_amount=$7, credit_amount=$8 WHERE id = $1`,
		x.ID, x.DPP, x.PPN, x.PPnBM, x.Total, x.ARAmount, x.RefundAmount, x.CreditAmount); err != nil {
		return err
	}
	if err := writeLines(ctx, q, tReturnLines, x.ID, x.Lines); err != nil {
		return err
	}
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: x.Date.Time, SourceType: SourceReturn, SourceID: &x.ID, SourceNumber: x.Number,
		Memo: "Retur penjualan " + x.Number + " atas " + inv.Number, Lines: gl}); err != nil {
		return err
	}
	if err := refreshPaid(ctx, q, inv.ID); err != nil {
		return err
	}
	x.State = "posted"
	return audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "sales_return", EntityID: x.ID, Summary: x.Number + " Rp" + x.Total.StringFixed(0)})
}

// GetReturn loads a return with its lines.
func GetReturn(ctx context.Context, q dbx.Querier, id uuid.UUID) (*Return, error) {
	x := &Return{}
	err := q.QueryRow(ctx, `
		SELECT r.id, r.number, r.date, r.invoice_id, i.number, r.contact_id, c.name, r.warehouse_id, r.reason, r.refund_account_id,
		       r.dpp, r.ppn, r.ppnbm, r.total, r.ar_amount, r.refund_amount, r.credit_amount, r.state
		FROM sales_returns r JOIN sales_invoices i ON i.id = r.invoice_id JOIN contacts c ON c.id = r.contact_id
		WHERE r.business_id = $1 AND r.id = $2`, tenancy.From(ctx).ID, id).
		Scan(&x.ID, &x.Number, &x.Date.Time, &x.InvoiceID, &x.InvoiceNumber, &x.ContactID, &x.ContactName, &x.WarehouseID, &x.Reason, &x.RefundAccountID,
			&x.DPP, &x.PPN, &x.PPnBM, &x.Total, &x.ARAmount, &x.RefundAmount, &x.CreditAmount, &x.State)
	if dbx.IsNoRows(err) {
		return nil, httpjson.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	x.Lines, err = readLines(ctx, q, tReturnLines, id)
	return x, err
}

// VoidReturn takes the restocked goods back out and reverses the credit note.
func VoidReturn(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	x, err := GetReturn(ctx, q, id)
	if err != nil {
		return err
	}
	if x.State == "void" {
		return httpjson.Conflict("document_void", "already void")
	}
	if err := tenancy.CheckLockDate(ctx, x.Date.Time); err != nil {
		return err
	}
	var applied bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sales_deposit_applications a JOIN sales_deposits d ON d.id = a.deposit_id
		WHERE d.return_id = $1 AND a.state = 'posted')`, id).Scan(&applied); err != nil {
		return err
	}
	if applied {
		return httpjson.Conflict("deposit_applied", "the credit from this return was applied to an invoice; void that first")
	}
	if err := inventory.ReverseSource(ctx, q, SourceReturn, id); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceReturn, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE sales_returns SET state = 'void' WHERE id = $1`, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE sales_deposits SET state = 'void' WHERE return_id = $1`, id); err != nil {
		return err
	}
	if err := refreshPaid(ctx, q, x.InvoiceID); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: "sales_return", EntityID: id, Summary: x.Number})
}

// ---- handlers ----

func (h *handlers) listReturns(w http.ResponseWriter, r *http.Request) error {
	p, err := parseList(r)
	if err != nil {
		return err
	}
	args := []any{tenancy.From(r.Context()).ID}
	where := ""
	if p.contactID != nil {
		args = append(args, *p.contactID)
		where = " AND r.contact_id = $2"
	}
	rows, err := h.d.Pool.Query(r.Context(), `SELECT r.id, r.number, r.date, r.invoice_id, i.number, r.contact_id, c.name, r.total, r.state
		FROM sales_returns r JOIN sales_invoices i ON i.id = r.invoice_id JOIN contacts c ON c.id = r.contact_id
		WHERE r.business_id = $1`+where+` ORDER BY r.date DESC, r.number DESC LIMIT 500`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	type row struct {
		ID            uuid.UUID  `json:"id"`
		Number        string     `json:"number"`
		Date          datex.Date `json:"date"`
		InvoiceID     uuid.UUID  `json:"invoice_id"`
		InvoiceNumber string     `json:"invoice_number"`
		ContactID     uuid.UUID  `json:"contact_id"`
		ContactName   string     `json:"contact_name"`
		Total         money.D    `json:"total"`
		State         string     `json:"state"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.ID, &x.Number, &x.Date.Time, &x.InvoiceID, &x.InvoiceNumber, &x.ContactID, &x.ContactName, &x.Total, &x.State); err != nil {
			return err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) createReturn(w http.ResponseWriter, r *http.Request) error {
	var x Return
	if err := httpjson.Decode(r, &x); err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return CreateReturn(r.Context(), tx, &x) }); err != nil {
		return err
	}
	out, err := GetReturn(r.Context(), h.d.Pool, x.ID)
	if err != nil {
		return err
	}
	httpjson.Created(w, out)
	return nil
}

func (h *handlers) getReturn(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	x, err := GetReturn(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, x)
	return nil
}

func (h *handlers) voidReturn(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return VoidReturn(r.Context(), tx, id) }); err != nil {
		return err
	}
	return h.getReturn(w, r)
}
