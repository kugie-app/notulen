package purchases

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/inventory"
	"github.com/kugie-app/notulen/apps/api/internal/items"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// ReceiptLine is a goods receipt line. UnitCost is per line unit, without
// creditable PPN; it defaults to the order line's cost, else the item's buy
// price. QtyBilled is in the line's unit.
type ReceiptLine struct {
	ID          uuid.UUID  `json:"id"`
	OrderLineID *uuid.UUID `json:"order_line_id"`
	ItemID      uuid.UUID  `json:"item_id"`
	Description string     `json:"description"`
	Qty         money.D    `json:"qty"`
	UnitID      *uuid.UUID `json:"unit_id"`
	BaseQty     money.D    `json:"base_qty"`
	UnitCost    money.D    `json:"unit_cost"`
	Total       money.D    `json:"total"`
	QtyBilled   money.D    `json:"qty_billed"` // in the line's unit
	ValueBilled money.D    `json:"value_billed"`
	// Response only: billed and still to bill, in base units and in the
	// line's unit.
	BaseQtyBilled   money.D `json:"base_qty_billed"`
	QtyUnbilled     money.D `json:"qty_unbilled"`
	BaseQtyUnbilled money.D `json:"base_qty_unbilled"`
}

// Receipt is a goods receipt: stock in, Dr inventory / Cr GRNI.
type Receipt struct {
	ID           uuid.UUID     `json:"id"`
	Number       string        `json:"number"`
	Date         datex.Date    `json:"date"`
	SupplierID   uuid.UUID     `json:"supplier_id"`
	SupplierName string        `json:"supplier_name"`
	OrderID      *uuid.UUID    `json:"order_id"`
	WarehouseID  uuid.UUID     `json:"warehouse_id"`
	SupplierRef  string        `json:"supplier_ref"`
	Total        money.D       `json:"total"`
	Status       string        `json:"status"`
	Memo         string        `json:"memo"`
	Lines        []ReceiptLine `json:"lines"`
}

func receiptBilled(ctx context.Context, q dbx.Querier, id uuid.UUID) (bool, error) {
	var used bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM purchase_bill_lines bl JOIN goods_receipt_lines rl ON rl.id = bl.receipt_line_id
			JOIN purchase_bills b ON b.id = bl.bill_id WHERE rl.receipt_id = $1 AND b.status <> 'void')`, id).Scan(&used)
	return used, err
}

// SaveReceipt creates (r.ID == Nil) or replaces a goods receipt. A receipt
// that has been billed can't be edited or voided.
func SaveReceipt(ctx context.Context, q dbx.Querier, r *Receipt) error {
	b := tenancy.From(ctx)
	f := map[string]string{}
	if r.Date.IsZero() {
		f["date"] = "required"
	}
	if len(r.Lines) == 0 {
		f["lines"] = "required"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, r.Date.Time); err != nil {
		return err
	}
	sup, err := supplier(ctx, q, r.SupplierID)
	if err != nil {
		return err
	}
	r.SupplierName = sup.Name
	var orderWarehouse *uuid.UUID
	if r.OrderID != nil {
		var osup uuid.UUID
		var status string
		if err := q.QueryRow(ctx, `SELECT supplier_id, status, warehouse_id FROM purchase_orders WHERE business_id = $1 AND id = $2`, b.ID, *r.OrderID).
			Scan(&osup, &status, &orderWarehouse); err != nil {
			return errNotOpen("order_id")
		}
		if osup != r.SupplierID {
			return httpjson.Invalid(map[string]string{"order_id": "other_supplier"})
		}
		if status == "void" || status == "closed" {
			return httpjson.Conflict("order_closed", "this order is closed or void")
		}
	}
	if r.WarehouseID == uuid.Nil {
		if orderWarehouse != nil {
			r.WarehouseID = *orderWarehouse
		} else if r.WarehouseID, err = inventory.DefaultWarehouse(ctx, q); err != nil {
			return err
		}
	}

	action := "create"
	var oldOrder *uuid.UUID
	if r.ID == uuid.Nil {
		if r.Number, err = numbering.Next(ctx, q, b.ID, SourceReceipt, r.Date.Time); err != nil {
			return err
		}
		if err := q.QueryRow(ctx, `INSERT INTO goods_receipts (business_id, number, date, supplier_id, warehouse_id) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			b.ID, r.Number, r.Date.Time, r.SupplierID, r.WarehouseID).Scan(&r.ID); err != nil {
			if dbx.IsForeignKeyViolation(err) {
				return errNotOpen("warehouse_id")
			}
			return err
		}
	} else {
		action = "update"
		var status string
		var oldDate time.Time
		if err := q.QueryRow(ctx, `SELECT number, status, date, order_id FROM goods_receipts WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, r.ID).
			Scan(&r.Number, &status, &oldDate, &oldOrder); err != nil {
			if dbx.IsNoRows(err) {
				return httpjson.ErrNotFound
			}
			return err
		}
		if status == "void" {
			return errVoid
		}
		if err := tenancy.CheckLockDate(ctx, oldDate); err != nil {
			return err
		}
		billed, err := receiptBilled(ctx, q, r.ID)
		if err != nil {
			return err
		}
		if billed {
			return httpjson.Conflict("receipt_billed", "this receipt has been billed; void the bill first")
		}
		if err := inventory.ReverseSource(ctx, q, SourceReceipt, r.ID); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `DELETE FROM goods_receipt_lines WHERE receipt_id = $1`, r.ID); err != nil {
			return err
		}
	}
	if _, err := q.Exec(ctx, `UPDATE goods_receipts SET date=$3, supplier_id=$4, order_id=$5, warehouse_id=$6, supplier_ref=$7, memo=$8, status='posted', updated_at=now()
		WHERE business_id=$1 AND id=$2`, b.ID, r.ID, r.Date.Time, r.SupplierID, r.OrderID, r.WarehouseID, r.SupplierRef, r.Memo); err != nil {
		if dbx.IsForeignKeyViolation(err) {
			return errNotOpen("warehouse_id")
		}
		return err
	}
	// The order's quantities without this receipt, so the over-receipt check is right.
	if err := refreshOrder(ctx, q, oldOrder); err != nil {
		return err
	}
	if err := refreshOrder(ctx, q, r.OrderID); err != nil {
		return err
	}

	grni, err := ledger.Mapped(ctx, q, "grni")
	if err != nil {
		return err
	}
	byAcct := map[uuid.UUID]money.D{}
	var order []uuid.UUID
	r.Total = money.Zero
	received := map[uuid.UUID]money.D{} // order line -> qty received on this receipt
	for i := range r.Lines {
		l := &r.Lines[i]
		if l.OrderLineID != nil {
			ol, err := getOrderLine(ctx, q, *l.OrderLineID)
			if err != nil {
				return httpjson.Invalid(map[string]string{lineField(i, "order_line_id"): "not_found"})
			}
			if ol.SupplierID != r.SupplierID || (r.OrderID != nil && ol.OrderID != *r.OrderID) {
				return httpjson.Invalid(map[string]string{lineField(i, "order_line_id"): "other_order"})
			}
			if ol.ItemID == nil {
				return httpjson.Invalid(map[string]string{lineField(i, "order_line_id"): "item_not_stocked"})
			}
			if r.OrderID == nil {
				r.OrderID = &ol.OrderID
				if _, err := q.Exec(ctx, `UPDATE goods_receipts SET order_id = $2 WHERE id = $1`, r.ID, ol.OrderID); err != nil {
					return err
				}
			}
			l.ItemID = *ol.ItemID
			l.UnitID = ol.UnitID
			if l.Description == "" {
				l.Description = ol.Description
			}
			remaining := ol.Qty.Sub(ol.QtyReceived).Sub(received[ol.ID])
			if l.Qty.IsZero() {
				l.Qty = remaining
			}
			if l.Qty.GreaterThan(remaining) {
				return httpjson.Invalid(map[string]string{lineField(i, "qty"): "exceeds_ordered"})
			}
			received[ol.ID] = received[ol.ID].Add(l.Qty)
			if l.UnitCost.IsZero() {
				l.UnitCost = ol.UnitCost
			}
		}
		if !l.Qty.IsPositive() {
			return httpjson.Invalid(map[string]string{lineField(i, "qty"): "must_be_positive"})
		}
		if l.UnitCost.IsNegative() {
			return httpjson.Invalid(map[string]string{lineField(i, "unit_cost"): "negative"})
		}
		it, err := items.Get(ctx, q, l.ItemID)
		if err != nil {
			return httpjson.Invalid(map[string]string{lineField(i, "item_id"): "not_found"})
		}
		if !items.IsStocked(it) {
			return httpjson.Invalid(map[string]string{lineField(i, "item_id"): "item_not_stocked"})
		}
		if l.Description == "" {
			l.Description = it.Name
		}
		if l.UnitCost.IsZero() && l.OrderLineID == nil {
			l.UnitCost = it.BuyPrice
		}
		if l.BaseQty, err = items.ToBaseQty(ctx, q, it, l.UnitID, l.Qty); err != nil {
			return httpjson.Invalid(map[string]string{lineField(i, "unit_id"): "unit_not_on_item"})
		}
		l.Total = money.Round2(l.Qty.Mul(l.UnitCost))
		l.QtyBilled, l.ValueBilled = money.Zero, money.Zero
		if err := q.QueryRow(ctx, `
			INSERT INTO goods_receipt_lines (receipt_id, business_id, line_no, order_line_id, item_id, description, qty, unit_id, base_qty, unit_cost, total)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
			r.ID, b.ID, i+1, l.OrderLineID, l.ItemID, l.Description, l.Qty, l.UnitID, l.BaseQty, l.UnitCost, l.Total).Scan(&l.ID); err != nil {
			return err
		}
		if err := inventory.Receive(ctx, q, inventory.ReceiveInput{ItemID: l.ItemID, WarehouseID: r.WarehouseID, Date: r.Date.Time,
			Qty: l.BaseQty, UnitCost: l.Total.DivRound(l.BaseQty, 4), TotalCost: l.Total,
			Source: inventory.Source{SourceType: SourceReceipt, SourceID: r.ID, SourceLineID: &l.ID, SourceNumber: r.Number}}); err != nil {
			return err
		}
		acct, err := items.InventoryAccount(ctx, q, it)
		if err != nil {
			return err
		}
		if _, ok := byAcct[acct]; !ok {
			order = append(order, acct)
			byAcct[acct] = money.Zero
		}
		byAcct[acct] = byAcct[acct].Add(l.Total)
		r.Total = r.Total.Add(l.Total)
	}
	if _, err := q.Exec(ctx, `UPDATE goods_receipts SET total = $2 WHERE id = $1`, r.ID, r.Total); err != nil {
		return err
	}
	desc := "Penerimaan barang " + r.Number + " - " + sup.Name
	lines := make([]ledger.Line, 0, len(order)+1)
	for _, a := range order {
		lines = append(lines, ledger.Dr(a, byAcct[a], desc))
	}
	lines = append(lines, ledger.Cr(grni, r.Total, desc).WithContact(&r.SupplierID))
	if _, err := ledger.Repost(ctx, q, ledger.Entry{Date: r.Date.Time, SourceType: SourceReceipt, SourceID: &r.ID, SourceNumber: r.Number,
		Memo: desc, Lines: lines}); err != nil {
		return err
	}
	if err := refreshOrder(ctx, q, r.OrderID); err != nil {
		return err
	}
	r.Status = "posted"
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: SourceReceipt, EntityID: r.ID, Summary: r.Number + " Rp" + r.Total.StringFixed(0)})
}

// VoidReceipt reverses an unbilled goods receipt.
func VoidReceipt(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	var number, status string
	var date time.Time
	var orderID *uuid.UUID
	if err := q.QueryRow(ctx, `SELECT number, status, date, order_id FROM goods_receipts WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, id).
		Scan(&number, &status, &date, &orderID); err != nil {
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		return err
	}
	if status == "void" {
		return errVoid
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	billed, err := receiptBilled(ctx, q, id)
	if err != nil {
		return err
	}
	if billed {
		return httpjson.Conflict("receipt_billed", "this receipt has been billed; void the bill first")
	}
	if err := inventory.ReverseSource(ctx, q, SourceReceipt, id); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceReceipt, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE goods_receipts SET status = 'void', updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	if err := refreshOrder(ctx, q, orderID); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: SourceReceipt, EntityID: id, Summary: number})
}

// GetReceipt loads a receipt with its lines.
func GetReceipt(ctx context.Context, q dbx.Querier, id uuid.UUID) (Receipt, error) {
	r := Receipt{ID: id, Lines: []ReceiptLine{}}
	err := q.QueryRow(ctx, `
		SELECT g.number, g.date, g.supplier_id, c.name, g.order_id, g.warehouse_id, g.supplier_ref, g.total, g.status, g.memo
		FROM goods_receipts g JOIN contacts c ON c.id = g.supplier_id WHERE g.business_id = $1 AND g.id = $2`, tenancy.From(ctx).ID, id).
		Scan(&r.Number, &r.Date.Time, &r.SupplierID, &r.SupplierName, &r.OrderID, &r.WarehouseID, &r.SupplierRef, &r.Total, &r.Status, &r.Memo)
	if dbx.IsNoRows(err) {
		return r, httpjson.ErrNotFound
	}
	if err != nil {
		return r, err
	}
	rows, err := q.Query(ctx, `SELECT rl.id, rl.order_line_id, rl.item_id, rl.description, rl.qty, rl.unit_id, rl.base_qty, rl.unit_cost, rl.total, rl.qty_billed, rl.value_billed,
			COALESCE((SELECT sum(bl.base_qty) FROM purchase_bill_lines bl JOIN purchase_bills b ON b.id = bl.bill_id
				WHERE bl.receipt_line_id = rl.id AND b.status <> 'void'), 0)
		FROM goods_receipt_lines rl WHERE rl.receipt_id = $1 ORDER BY rl.line_no`, id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var l ReceiptLine
		if err := rows.Scan(&l.ID, &l.OrderLineID, &l.ItemID, &l.Description, &l.Qty, &l.UnitID, &l.BaseQty, &l.UnitCost, &l.Total, &l.QtyBilled, &l.ValueBilled, &l.BaseQtyBilled); err != nil {
			return r, err
		}
		l.QtyUnbilled = l.Qty.Sub(l.QtyBilled)
		l.BaseQtyUnbilled = l.BaseQty.Sub(l.BaseQtyBilled)
		r.Lines = append(r.Lines, l)
	}
	return r, rows.Err()
}

// refreshReceipts recomputes billed quantities and values of receipt lines
// and the status of their receipts.
func refreshReceipts(ctx context.Context, q dbx.Querier, receiptLineIDs []uuid.UUID) error {
	if len(receiptLineIDs) == 0 {
		return nil
	}
	if _, err := q.Exec(ctx, `
		UPDATE goods_receipt_lines rl SET
			qty_billed = COALESCE((SELECT round(sum(bl.base_qty) * rl.qty / rl.base_qty, 4) FROM purchase_bill_lines bl JOIN purchase_bills b ON b.id = bl.bill_id
				WHERE bl.receipt_line_id = rl.id AND b.status <> 'void'), 0),
			value_billed = COALESCE((SELECT sum(bl.grni_amount) FROM purchase_bill_lines bl JOIN purchase_bills b ON b.id = bl.bill_id
				WHERE bl.receipt_line_id = rl.id AND b.status <> 'void'), 0)
		WHERE rl.id = ANY($1)`, receiptLineIDs); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `
		UPDATE goods_receipts g SET status = CASE
			WHEN NOT EXISTS (SELECT 1 FROM goods_receipt_lines WHERE receipt_id = g.id AND qty_billed < qty) THEN 'billed' ELSE 'posted' END
		WHERE g.status <> 'void' AND g.id IN (SELECT receipt_id FROM goods_receipt_lines WHERE id = ANY($1))`, receiptLineIDs)
	return err
}
