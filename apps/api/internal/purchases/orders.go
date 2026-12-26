package purchases

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/items"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// OrderLine is a purchase order line. QtyReceived and QtyBilled are in the
// line's unit.
type OrderLine struct {
	ID          uuid.UUID    `json:"id"`
	ItemID      *uuid.UUID   `json:"item_id"`
	AccountID   *uuid.UUID   `json:"account_id"`
	Description string       `json:"description"`
	Qty         money.D      `json:"qty"`
	UnitID      *uuid.UUID   `json:"unit_id"`
	BaseQty     money.D      `json:"base_qty"`
	UnitPrice   money.D      `json:"unit_price"`
	Discount    tax.Discount `json:"discount"`
	TaxIDs      []uuid.UUID  `json:"tax_ids"`
	TaxGroupID  *uuid.UUID   `json:"tax_group_id,omitempty"`
	DPP         money.D      `json:"dpp"`
	PPN         money.D      `json:"ppn"`
	PPnBM       money.D      `json:"ppnbm"`
	Total       money.D      `json:"total"`
	UnitCost    money.D      `json:"unit_cost"`
	QtyReceived money.D      `json:"qty_received"`
	QtyBilled   money.D      `json:"qty_billed"`
}

// Order is a purchase order. It does not post to the ledger.
type Order struct {
	ID               uuid.UUID    `json:"id"`
	Number           string       `json:"number"`
	Date             datex.Date   `json:"date"`
	ExpectedDate     datex.Date   `json:"expected_date"`
	SupplierID       uuid.UUID    `json:"supplier_id"`
	SupplierName     string       `json:"supplier_name"`
	SupplierRef      string       `json:"supplier_ref"`
	WarehouseID      *uuid.UUID   `json:"warehouse_id"`
	PricesIncludeTax *bool        `json:"prices_include_tax"`
	TransactionCode  string       `json:"transaction_code"`
	Discount         tax.Discount `json:"discount"`
	Subtotal         money.D      `json:"subtotal"`
	DiscountTotal    money.D      `json:"discount_total"`
	DPP              money.D      `json:"dpp"`
	PPN              money.D      `json:"ppn"`
	PPnBM            money.D      `json:"ppnbm"`
	Total            money.D      `json:"total"`
	Status           string       `json:"status"`
	Memo             string       `json:"memo"`
	Lines            []OrderLine  `json:"lines"`
	// RequestID is the approved purchase request the order came from, and
	// ApprovedTotal the most it may cost. Values from a client are ignored.
	RequestID     *uuid.UUID `json:"request_id"`
	ApprovedTotal *money.D   `json:"approved_total"`
}

func orderInUse(ctx context.Context, q dbx.Querier, id uuid.UUID) (bool, error) {
	var used bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM goods_receipts WHERE order_id = $1 AND status <> 'void')
		    OR EXISTS (SELECT 1 FROM purchase_bills WHERE order_id = $1 AND status <> 'void')
		    OR EXISTS (SELECT 1 FROM purchase_bill_lines bl JOIN purchase_order_lines ol ON ol.id = bl.order_line_id
		               JOIN purchase_bills b ON b.id = bl.bill_id WHERE ol.order_id = $1 AND b.status <> 'void')`, id).Scan(&used)
	return used, err
}

// SaveOrder creates (o.ID == Nil) or replaces a purchase order. An order
// that has receipts or bills can't be edited. One that came from a purchase
// request keeps its supplier and can't go above the approved total.
func SaveOrder(ctx context.Context, q dbx.Querier, o *Order) error {
	o.RequestID, o.ApprovedTotal = nil, nil
	if o.ID == uuid.Nil {
		o.Number = ""
	}
	return saveOrder(ctx, q, o)
}

// CreateApprovedOrder creates the order of an approved purchase request, with
// the number the request already has.
func CreateApprovedOrder(ctx context.Context, q dbx.Querier, o *Order, requestID uuid.UUID, number string, total money.D) error {
	o.ID, o.Number, o.RequestID, o.ApprovedTotal = uuid.Nil, number, &requestID, &total
	return saveOrder(ctx, q, o)
}

var errAboveApproved = httpjson.Conflict("above_approved", "this order can't cost more than what was approved; send a new purchase request")

// DeleteApprovedOrder removes the order of a request whose approval is taken
// back, so the next approval can use the number again. It refuses once
// something was built on the order or it was emailed to the supplier.
func DeleteApprovedOrder(ctx context.Context, q dbx.Querier, requestID uuid.UUID) error {
	b := tenancy.From(ctx)
	var id uuid.UUID
	var number, status string
	var date time.Time
	err := q.QueryRow(ctx, `SELECT id, number, status, date FROM purchase_orders WHERE business_id = $1 AND request_id = $2 FOR UPDATE`, b.ID, requestID).Scan(&id, &number, &status, &date)
	if dbx.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	used, err := orderInUse(ctx, q, id)
	if err != nil {
		return err
	}
	if used || status != "open" {
		return httpjson.Conflict("order_in_use", "this order was already received, billed, closed or voided")
	}
	var sent bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM email_log WHERE business_id = $1 AND entity = $2 AND entity_id = $3)`, b.ID, SourceOrder, id).Scan(&sent); err != nil {
		return err
	}
	if sent {
		return httpjson.Conflict("order_sent", "this order was already emailed to the supplier; void it instead")
	}
	if _, err := q.Exec(ctx, `DELETE FROM purchase_orders WHERE business_id = $1 AND id = $2`, b.ID, id); err != nil {
		if dbx.IsForeignKeyViolation(err) { // a voided receipt or bill still points at it
			return httpjson.Conflict("order_in_use", "this order was already received, billed, closed or voided")
		}
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "delete", Entity: SourceOrder, EntityID: id, Summary: number})
}

func saveOrder(ctx context.Context, q dbx.Querier, o *Order) error {
	b := tenancy.From(ctx)
	f := map[string]string{}
	if o.Date.IsZero() {
		f["date"] = "required"
	}
	if len(o.Lines) == 0 {
		f["lines"] = "required"
	}
	for i, l := range o.Lines {
		if !l.Qty.IsPositive() {
			f[lineField(i, "qty")] = "must_be_positive"
		}
		if l.ItemID == nil && l.Description == "" {
			f[lineField(i, "item_id")] = "required"
		}
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, o.Date.Time); err != nil {
		return err
	}
	sup, err := supplier(ctx, q, o.SupplierID)
	if err != nil {
		return err
	}
	o.SupplierName = sup.Name
	if o.PricesIncludeTax == nil {
		v := sup.PricesIncludeTax
		o.PricesIncludeTax = &v
	}
	if o.TransactionCode == "" {
		o.TransactionCode = sup.PurchaseTransactionCode
	}
	// Item defaults and base quantities.
	tl := make([]taxLine, len(o.Lines))
	for i := range o.Lines {
		l := &o.Lines[i]
		l.BaseQty = l.Qty
		if l.ItemID != nil {
			it, err := items.Get(ctx, q, *l.ItemID)
			if err != nil {
				return httpjson.Invalid(map[string]string{lineField(i, "item_id"): "not_found"})
			}
			if l.Description == "" {
				l.Description = it.Name
			}
			if l.TaxIDs == nil && l.TaxGroupID == nil && it.PurchaseTaxID != nil {
				l.TaxIDs = []uuid.UUID{*it.PurchaseTaxID}
			}
			if l.BaseQty, err = items.ToBaseQty(ctx, q, it, l.UnitID, l.Qty); err != nil {
				return httpjson.Invalid(map[string]string{lineField(i, "unit_id"): "unit_not_on_item"})
			}
		}
		if l.AccountID != nil {
			if _, err := postableAccount(ctx, q, *l.AccountID, lineField(i, "account_id")); err != nil {
				return err
			}
		}
		tl[i] = taxLine{Qty: l.Qty, UnitPrice: l.UnitPrice, Discount: l.Discount, TaxIDs: &l.TaxIDs, TaxGroupID: l.TaxGroupID}
	}
	res, _, err := calculate(ctx, q, o.Date.Time, *o.PricesIncludeTax, o.TransactionCode, o.Discount, tl)
	if err != nil {
		return err
	}
	o.Subtotal, o.DiscountTotal, o.DPP, o.PPN, o.PPnBM, o.Total = res.Subtotal, res.Discount, res.DPP, res.PPN, res.PPnBM, res.Total

	action := "create"
	if o.ID == uuid.Nil {
		if o.Number == "" {
			if o.Number, err = numbering.Next(ctx, q, b.ID, SourceOrder, o.Date.Time); err != nil {
				return err
			}
		}
		if err := q.QueryRow(ctx, `INSERT INTO purchase_orders (business_id, number, date, supplier_id, request_id, approved_total) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
			b.ID, o.Number, o.Date.Time, o.SupplierID, o.RequestID, o.ApprovedTotal).Scan(&o.ID); err != nil {
			return err
		}
	} else {
		action = "update"
		var status string
		var oldDate time.Time
		var oldSupplier uuid.UUID
		if err := q.QueryRow(ctx, `SELECT number, status, date, supplier_id, request_id, approved_total FROM purchase_orders WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, o.ID).
			Scan(&o.Number, &status, &oldDate, &oldSupplier, &o.RequestID, &o.ApprovedTotal); err != nil {
			if dbx.IsNoRows(err) {
				return httpjson.ErrNotFound
			}
			return err
		}
		if status == "void" {
			return errVoid
		}
		if o.RequestID != nil && o.SupplierID != oldSupplier {
			return httpjson.Invalid(map[string]string{"supplier_id": "approved_supplier"})
		}
		if o.ApprovedTotal != nil && o.Total.GreaterThan(*o.ApprovedTotal) {
			return errAboveApproved
		}
		if err := tenancy.CheckLockDate(ctx, oldDate); err != nil {
			return err
		}
		used, err := orderInUse(ctx, q, o.ID)
		if err != nil {
			return err
		}
		if used {
			return httpjson.Conflict("order_in_use", "goods have been received or billed on this order; it can't be edited")
		}
		if _, err := q.Exec(ctx, `DELETE FROM purchase_order_lines WHERE order_id = $1`, o.ID); err != nil {
			return err
		}
	}
	if _, err := q.Exec(ctx, `
		UPDATE purchase_orders SET date=$3, expected_date=$4, supplier_id=$5, supplier_ref=$6, warehouse_id=$7, prices_include_tax=$8,
			transaction_code=$9, discount_percent=$10, discount_amount=$11, subtotal=$12, discount=$13, dpp=$14, ppn=$15, ppnbm=$16,
			total=$17, memo=$18, status='open', updated_at=now()
		WHERE business_id=$1 AND id=$2`,
		b.ID, o.ID, o.Date.Time, o.ExpectedDate.Ptr(), o.SupplierID, o.SupplierRef, o.WarehouseID, *o.PricesIncludeTax,
		o.TransactionCode, o.Discount.Percent, o.Discount.Amount, o.Subtotal, o.DiscountTotal, o.DPP, o.PPN, o.PPnBM, o.Total, o.Memo); err != nil {
		if dbx.IsForeignKeyViolation(err) {
			return httpjson.Invalid(map[string]string{"warehouse_id": "not_found"})
		}
		return err
	}
	for i := range o.Lines {
		l := &o.Lines[i]
		lr := res.Lines[i]
		l.DPP, l.PPN, l.PPnBM, l.Total = lr.DPP, lr.PPN, lr.PPnBM, lr.Total
		l.UnitCost = lr.DPP.Add(lr.PPnBM).DivRound(l.Qty, 4)
		l.QtyReceived, l.QtyBilled = money.Zero, money.Zero
		if err := q.QueryRow(ctx, `
			INSERT INTO purchase_order_lines (order_id, business_id, line_no, item_id, account_id, description, qty, unit_id, base_qty,
				unit_price, discount_percent, discount_amount, tax_ids, dpp, ppn, ppnbm, total, unit_cost)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18) RETURNING id`,
			o.ID, b.ID, i+1, l.ItemID, l.AccountID, l.Description, l.Qty, l.UnitID, l.BaseQty, l.UnitPrice, l.Discount.Percent,
			l.Discount.Amount, l.TaxIDs, l.DPP, l.PPN, l.PPnBM, l.Total, l.UnitCost).Scan(&l.ID); err != nil {
			return err
		}
	}
	o.Status = "open"
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: SourceOrder, EntityID: o.ID, Summary: o.Number + " Rp" + o.Total.StringFixed(0)})
}

// GetOrder loads an order with its lines.
func GetOrder(ctx context.Context, q dbx.Querier, id uuid.UUID) (Order, error) {
	o := Order{ID: id, Lines: []OrderLine{}}
	var expected *time.Time
	incl := false
	err := q.QueryRow(ctx, `
		SELECT o.number, o.date, o.expected_date, o.supplier_id, c.name, o.supplier_ref, o.warehouse_id, o.prices_include_tax, o.transaction_code,
			o.discount_percent, o.discount_amount, o.subtotal, o.discount, o.dpp, o.ppn, o.ppnbm, o.total, o.status, o.memo,
			o.request_id, o.approved_total
		FROM purchase_orders o JOIN contacts c ON c.id = o.supplier_id WHERE o.business_id = $1 AND o.id = $2`, tenancy.From(ctx).ID, id).
		Scan(&o.Number, &o.Date.Time, &expected, &o.SupplierID, &o.SupplierName, &o.SupplierRef, &o.WarehouseID, &incl, &o.TransactionCode,
			&o.Discount.Percent, &o.Discount.Amount, &o.Subtotal, &o.DiscountTotal, &o.DPP, &o.PPN, &o.PPnBM, &o.Total, &o.Status, &o.Memo,
			&o.RequestID, &o.ApprovedTotal)
	if dbx.IsNoRows(err) {
		return o, httpjson.ErrNotFound
	}
	if err != nil {
		return o, err
	}
	o.PricesIncludeTax = &incl
	if expected != nil {
		o.ExpectedDate = datex.Of(*expected)
	}
	rows, err := q.Query(ctx, `
		SELECT id, item_id, account_id, description, qty, unit_id, base_qty, unit_price, discount_percent, discount_amount, tax_ids,
			dpp, ppn, ppnbm, total, unit_cost, qty_received, qty_billed
		FROM purchase_order_lines WHERE order_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return o, err
	}
	defer rows.Close()
	for rows.Next() {
		var l OrderLine
		if err := rows.Scan(&l.ID, &l.ItemID, &l.AccountID, &l.Description, &l.Qty, &l.UnitID, &l.BaseQty, &l.UnitPrice, &l.Discount.Percent,
			&l.Discount.Amount, &l.TaxIDs, &l.DPP, &l.PPN, &l.PPnBM, &l.Total, &l.UnitCost, &l.QtyReceived, &l.QtyBilled); err != nil {
			return o, err
		}
		o.Lines = append(o.Lines, l)
	}
	return o, rows.Err()
}

// refreshOrder recomputes received and billed quantities and the status.
// Stock received on a bill without a goods receipt counts as received.
func refreshOrder(ctx context.Context, q dbx.Querier, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	if _, err := q.Exec(ctx, `
		UPDATE purchase_order_lines ol SET
			qty_received = COALESCE((SELECT sum(rl.qty) FROM goods_receipt_lines rl JOIN goods_receipts r ON r.id = rl.receipt_id
				WHERE rl.order_line_id = ol.id AND r.status <> 'void'), 0)
				+ COALESCE((SELECT sum(bl.qty) FROM purchase_bill_lines bl JOIN purchase_bills b ON b.id = bl.bill_id
				WHERE bl.order_line_id = ol.id AND bl.receipt_line_id IS NULL AND b.status <> 'void'), 0),
			qty_billed = COALESCE((SELECT sum(bl.qty) FROM purchase_bill_lines bl JOIN purchase_bills b ON b.id = bl.bill_id
				WHERE bl.order_line_id = ol.id AND b.status <> 'void'), 0)
		WHERE ol.order_id = $1`, *id); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `
		UPDATE purchase_orders o SET status = CASE
			WHEN o.status IN ('void','closed') THEN o.status
			WHEN NOT EXISTS (SELECT 1 FROM purchase_order_lines WHERE order_id = o.id AND (qty_received < qty OR qty_billed < qty)) THEN 'received'
			WHEN EXISTS (SELECT 1 FROM purchase_order_lines WHERE order_id = o.id AND (qty_received > 0 OR qty_billed > 0)) THEN 'partial'
			ELSE 'open' END, updated_at = now()
		WHERE o.id = $1`, *id)
	return err
}

// SetOrderStatus closes, reopens or voids an order. Void needs no live
// receipts or bills.
func SetOrderStatus(ctx context.Context, q dbx.Querier, id uuid.UUID, action string) error {
	b := tenancy.From(ctx)
	var number, status string
	var date time.Time
	if err := q.QueryRow(ctx, `SELECT number, status, date FROM purchase_orders WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, id).
		Scan(&number, &status, &date); err != nil {
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		return err
	}
	if status == "void" {
		return errVoid
	}
	switch action {
	case "close":
		if _, err := q.Exec(ctx, `UPDATE purchase_orders SET status = 'closed', updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
	case "reopen":
		if _, err := q.Exec(ctx, `UPDATE purchase_orders SET status = 'open' WHERE id = $1`, id); err != nil {
			return err
		}
		if err := refreshOrder(ctx, q, &id); err != nil {
			return err
		}
	case "void":
		if err := tenancy.CheckLockDate(ctx, date); err != nil {
			return err
		}
		used, err := orderInUse(ctx, q, id)
		if err != nil {
			return err
		}
		if used {
			return httpjson.Conflict("order_in_use", "void the receipts and bills of this order first")
		}
		if _, err := q.Exec(ctx, `UPDATE purchase_orders SET status = 'void', updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
	default:
		return httpjson.Invalid(map[string]string{"action": "invalid"})
	}
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: SourceOrder, EntityID: id, Summary: number})
}

// How the prices on a purchase request treat PPN.
const (
	NoPPN       = "none"
	PPNExcluded = "excluded"
	PPNIncluded = "included"
)

// Quote turns the lines of a purchase request into an order that isn't saved
// yet, with PPN and totals worked out as SaveOrder will.
func Quote(ctx context.Context, q dbx.Querier, date time.Time, ppn, code string, lines []OrderLine) (Order, error) {
	incl := ppn == PPNIncluded
	o := Order{Date: datex.Of(date), PricesIncludeTax: &incl, TransactionCode: code, Lines: lines}
	taxes := []uuid.UUID{}
	if ppn != NoPPN {
		var id uuid.UUID
		err := q.QueryRow(ctx, `SELECT id FROM taxes WHERE business_id = $1 AND kind = 'PPN' AND NOT is_withholding AND NOT is_archived AND rate > 0
			AND (effective_from IS NULL OR effective_from <= $2) AND (effective_to IS NULL OR effective_to >= $2) ORDER BY rate DESC, code LIMIT 1`, tenancy.From(ctx).ID, date).Scan(&id)
		if dbx.IsNoRows(err) {
			return o, httpjson.Invalid(map[string]string{"ppn": "not_found"})
		}
		if err != nil {
			return o, err
		}
		taxes = append(taxes, id)
	}
	tl := make([]taxLine, len(lines))
	for i := range lines {
		lines[i].TaxIDs = taxes
		tl[i] = taxLine{Qty: lines[i].Qty, UnitPrice: lines[i].UnitPrice, TaxIDs: &lines[i].TaxIDs}
	}
	res, _, err := calculate(ctx, q, date, incl, code, o.Discount, tl)
	if err != nil {
		return o, err
	}
	o.Subtotal, o.DPP, o.PPN, o.Total = res.Subtotal, res.DPP, res.PPN, res.Total
	for i, r := range res.Lines {
		lines[i].DPP, lines[i].PPN, lines[i].Total = r.DPP, r.PPN, r.Total
	}
	return o, nil
}

// orderLine loads an order line of the business with its order's supplier.
type orderLineRef struct {
	OrderLine
	OrderID    uuid.UUID
	SupplierID uuid.UUID
	Status     string
}

func getOrderLine(ctx context.Context, q dbx.Querier, id uuid.UUID) (orderLineRef, error) {
	var r orderLineRef
	err := q.QueryRow(ctx, `
		SELECT ol.id, ol.order_id, o.supplier_id, o.status, ol.item_id, ol.account_id, ol.description, ol.qty, ol.unit_id, ol.base_qty,
			ol.unit_price, ol.discount_percent, ol.discount_amount, ol.tax_ids, ol.unit_cost, ol.qty_received, ol.qty_billed
		FROM purchase_order_lines ol JOIN purchase_orders o ON o.id = ol.order_id
		WHERE ol.business_id = $1 AND ol.id = $2`, tenancy.From(ctx).ID, id).
		Scan(&r.ID, &r.OrderID, &r.SupplierID, &r.Status, &r.ItemID, &r.AccountID, &r.Description, &r.Qty, &r.UnitID, &r.BaseQty,
			&r.UnitPrice, &r.Discount.Percent, &r.Discount.Amount, &r.TaxIDs, &r.UnitCost, &r.QtyReceived, &r.QtyBilled)
	return r, err
}
