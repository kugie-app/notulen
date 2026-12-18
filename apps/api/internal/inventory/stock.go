// Package inventory is the perpetual stock ledger: warehouses, stock moves,
// FIFO cost layers and running average cost, plus the stock documents it
// owns end to end (adjustments, transfers, stock counts) and stock reports.
//
// Receive, Issue and ReverseSource are the service API for other modules.
// They run inside the caller's transaction and never post to the ledger:
// the caller posts GRNI / COGS with the cost Issue returns.
//
// Costing:
//   - average: one running quantity and value per item and warehouse; an
//     issue costs qty × value/qty (the whole value when it empties the stock).
//   - fifo: each receipt is a layer; an issue consumes the oldest layers
//     (by date, then entry order) and records what it took so a reversal can
//     put it back.
//   - With negative stock allowed, the part of an issue with no stock behind
//     it is costed at the last receipt cost, and the next FIFO receipt first
//     fills the shortfall.
//
// Moves are applied in entry order. A back-dated document does not re-cost
// later issues; that is a known simplification.
package inventory

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// ErrInsufficientStock is returned when an issue or reversal would take a
// warehouse below zero and the business does not allow negative stock.
var ErrInsufficientStock = httpjson.Conflict("insufficient_stock", "not enough stock in this warehouse")

// ErrStockUsed is returned when reversing a FIFO receipt whose layer was
// already consumed; reverse the later issues first.
var ErrStockUsed = httpjson.Conflict("stock_already_used", "stock from this document has already been issued; reverse the later documents first")

// Source identifies the document line behind a move.
type Source struct {
	SourceType   string // goods_receipt, sales_invoice, stock_adjustment, ...
	SourceID     uuid.UUID
	SourceLineID *uuid.UUID
	SourceNumber string
}

// ReceiveInput adds stock. TotalCost, when non-zero, is used as the value
// received (so transfers keep the exact value); otherwise it is
// round2(Qty × UnitCost).
type ReceiveInput struct {
	ItemID      uuid.UUID
	WarehouseID uuid.UUID
	Date        time.Time
	Qty         money.D // in the item's base unit, > 0
	UnitCost    money.D
	TotalCost   money.D
	Source
}

// IssueInput removes stock.
type IssueInput struct {
	ItemID      uuid.UUID
	WarehouseID uuid.UUID
	Date        time.Time
	Qty         money.D // base unit, > 0
	Source
}

type itemInfo struct {
	costing string
	stocked bool
}

func loadItem(ctx context.Context, q dbx.Querier, businessID, itemID uuid.UUID) (itemInfo, error) {
	var it itemInfo
	var typ string
	var track bool
	err := q.QueryRow(ctx, `SELECT costing_method, type, track_stock FROM items WHERE business_id = $1 AND id = $2`, businessID, itemID).
		Scan(&it.costing, &typ, &track)
	if dbx.IsNoRows(err) {
		return it, httpjson.Invalid(map[string]string{"item_id": "not_found"})
	}
	it.stocked = typ == "inventory" && track
	if err == nil && !it.stocked {
		return it, httpjson.Invalid(map[string]string{"item_id": "item_not_stocked"})
	}
	return it, err
}

func checkWarehouse(ctx context.Context, q dbx.Querier, businessID, id uuid.UUID) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM warehouses WHERE business_id = $1 AND id = $2)`, businessID, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return httpjson.Invalid(map[string]string{"warehouse_id": "not_found"})
	}
	return nil
}

type balance struct {
	qty, value, lastCost money.D
}

// lockBalance returns the item/warehouse balance, creating and locking it.
func lockBalance(ctx context.Context, q dbx.Querier, businessID, itemID, warehouseID uuid.UUID) (balance, error) {
	var b balance
	if _, err := q.Exec(ctx, `INSERT INTO stock_balances (business_id, item_id, warehouse_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		businessID, itemID, warehouseID); err != nil {
		return b, err
	}
	err := q.QueryRow(ctx, `SELECT qty, value, last_unit_cost FROM stock_balances WHERE business_id = $1 AND item_id = $2 AND warehouse_id = $3 FOR UPDATE`,
		businessID, itemID, warehouseID).Scan(&b.qty, &b.value, &b.lastCost)
	return b, err
}

func saveBalance(ctx context.Context, q dbx.Querier, businessID, itemID, warehouseID uuid.UUID, b balance) error {
	_, err := q.Exec(ctx, `UPDATE stock_balances SET qty = $4, value = $5, last_unit_cost = $6 WHERE business_id = $1 AND item_id = $2 AND warehouse_id = $3`,
		businessID, itemID, warehouseID, b.qty, b.value, b.lastCost)
	return err
}

// AllowNegativeStock reports the business setting (default false).
func AllowNegativeStock(ctx context.Context, q dbx.Querier, businessID uuid.UUID) (bool, error) {
	var v bool
	err := q.QueryRow(ctx, `SELECT allow_negative_stock FROM inventory_settings WHERE business_id = $1`, businessID).Scan(&v)
	if dbx.IsNoRows(err) {
		return false, nil
	}
	return v, err
}

func positive(qty money.D) error {
	if !qty.IsPositive() {
		return httpjson.Invalid(map[string]string{"qty": "must_be_positive"})
	}
	return nil
}

// Receive adds stock and, for FIFO items, a cost layer.
func Receive(ctx context.Context, q dbx.Querier, in ReceiveInput) error {
	b := tenancy.From(ctx)
	if err := positive(in.Qty); err != nil {
		return err
	}
	it, err := loadItem(ctx, q, b.ID, in.ItemID)
	if err != nil {
		return err
	}
	if err := checkWarehouse(ctx, q, b.ID, in.WarehouseID); err != nil {
		return err
	}
	if in.UnitCost.IsNegative() || in.TotalCost.IsNegative() {
		return httpjson.Invalid(map[string]string{"unit_cost": "negative"})
	}
	qty := in.Qty.Round(4)
	total := money.Round2(in.TotalCost)
	if total.IsZero() {
		total = money.Round2(qty.Mul(in.UnitCost))
	}
	unit := in.UnitCost
	if unit.IsZero() || !in.TotalCost.IsZero() {
		unit = total.DivRound(qty, 4)
	}
	bal, err := lockBalance(ctx, q, b.ID, in.ItemID, in.WarehouseID)
	if err != nil {
		return err
	}
	var moveID uuid.UUID
	if err := q.QueryRow(ctx, `
		INSERT INTO stock_moves (business_id, item_id, warehouse_id, date, qty_in, unit_cost, total_cost, source_type, source_id, source_line_id, source_number)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
		b.ID, in.ItemID, in.WarehouseID, in.Date, qty, unit, total, in.SourceType, in.SourceID, in.SourceLineID, in.SourceNumber).Scan(&moveID); err != nil {
		return err
	}
	if it.costing == "fifo" {
		remaining, remValue := qty, total
		if bal.qty.IsNegative() { // fill a shortfall left by negative stock
			fill := bal.qty.Neg()
			if fill.GreaterThan(qty) {
				fill = qty
			}
			// The shortfall was costed when it was issued (bal.value is its
			// negative value); this receipt absorbs exactly that value so
			// the stock value keeps matching the ledger.
			fillValue := bal.value.Neg()
			if !fill.Equal(bal.qty.Neg()) {
				fillValue = money.Round2(fillValue.Mul(fill).Div(bal.qty.Neg()))
			}
			remaining = qty.Sub(fill)
			remValue = total.Sub(fillValue)
			if remaining.IsZero() {
				remValue = money.Zero
			}
		}
		if _, err := q.Exec(ctx, `
			INSERT INTO stock_layers (business_id, item_id, warehouse_id, move_id, date, qty, remaining_qty, unit_cost, remaining_value)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, b.ID, in.ItemID, in.WarehouseID, moveID, in.Date, qty, remaining, unit, remValue); err != nil {
			return err
		}
	}
	bal.qty = bal.qty.Add(qty)
	bal.value = bal.value.Add(total)
	bal.lastCost = unit
	return saveBalance(ctx, q, b.ID, in.ItemID, in.WarehouseID, bal)
}

// Issue removes stock and returns its cost (FIFO or average).
func Issue(ctx context.Context, q dbx.Querier, in IssueInput) (money.D, error) {
	b := tenancy.From(ctx)
	if err := positive(in.Qty); err != nil {
		return money.Zero, err
	}
	it, err := loadItem(ctx, q, b.ID, in.ItemID)
	if err != nil {
		return money.Zero, err
	}
	if err := checkWarehouse(ctx, q, b.ID, in.WarehouseID); err != nil {
		return money.Zero, err
	}
	qty := in.Qty.Round(4)
	bal, err := lockBalance(ctx, q, b.ID, in.ItemID, in.WarehouseID)
	if err != nil {
		return money.Zero, err
	}
	if bal.qty.LessThan(qty) {
		allow, err := AllowNegativeStock(ctx, q, b.ID)
		if err != nil {
			return money.Zero, err
		}
		if !allow {
			return money.Zero, ErrInsufficientStock
		}
	}
	var moveID uuid.UUID
	if err := q.QueryRow(ctx, `
		INSERT INTO stock_moves (business_id, item_id, warehouse_id, date, qty_out, source_type, source_id, source_line_id, source_number)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		b.ID, in.ItemID, in.WarehouseID, in.Date, qty, in.SourceType, in.SourceID, in.SourceLineID, in.SourceNumber).Scan(&moveID); err != nil {
		return money.Zero, err
	}
	cost := money.Zero
	if it.costing == "fifo" {
		need := qty
		type layer struct {
			id                     uuid.UUID
			remaining, unit, value money.D
		}
		rows, err := q.Query(ctx, `
			SELECT id, remaining_qty, unit_cost, remaining_value FROM stock_layers
			WHERE business_id = $1 AND item_id = $2 AND warehouse_id = $3 AND remaining_qty > 0
			ORDER BY date, seq FOR UPDATE`, b.ID, in.ItemID, in.WarehouseID)
		if err != nil {
			return money.Zero, err
		}
		var layers []layer
		for rows.Next() {
			var l layer
			if err := rows.Scan(&l.id, &l.remaining, &l.unit, &l.value); err != nil {
				rows.Close()
				return money.Zero, err
			}
			layers = append(layers, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return money.Zero, err
		}
		for _, l := range layers {
			if need.IsZero() {
				break
			}
			take, part := l.remaining, l.value
			if need.LessThan(l.remaining) {
				take = need
				part = money.Round2(take.Mul(l.unit))
			}
			if _, err := q.Exec(ctx, `UPDATE stock_layers SET remaining_qty = remaining_qty - $2, remaining_value = remaining_value - $3 WHERE id = $1`,
				l.id, take, part); err != nil {
				return money.Zero, err
			}
			if _, err := q.Exec(ctx, `INSERT INTO stock_layer_consumptions (move_id, layer_id, qty, cost) VALUES ($1,$2,$3,$4)`,
				moveID, l.id, take, part); err != nil {
				return money.Zero, err
			}
			cost = cost.Add(part)
			need = need.Sub(take)
		}
		if need.IsPositive() { // negative stock: cost the rest at the last receipt cost
			cost = cost.Add(money.Round2(need.Mul(bal.lastCost)))
		}
	} else {
		switch {
		case bal.qty.IsPositive() && qty.Equal(bal.qty):
			cost = bal.value
		case bal.qty.IsPositive() && qty.LessThan(bal.qty):
			cost = money.Round2(qty.Mul(bal.value).Div(bal.qty))
		case bal.qty.IsPositive(): // more than on hand (negative allowed)
			cost = bal.value.Add(money.Round2(qty.Sub(bal.qty).Mul(bal.lastCost)))
		default:
			cost = money.Round2(qty.Mul(bal.lastCost))
		}
	}
	if _, err := q.Exec(ctx, `UPDATE stock_moves SET total_cost = $2, unit_cost = $3 WHERE id = $1`, moveID, cost, cost.DivRound(qty, 4)); err != nil {
		return money.Zero, err
	}
	bal.qty = bal.qty.Sub(qty)
	bal.value = bal.value.Sub(cost)
	return cost, saveBalance(ctx, q, b.ID, in.ItemID, in.WarehouseID, bal)
}

// ReverseSource undoes every stock move of a document, newest first:
// issues put their FIFO layers and value back, receipts are removed. Callers
// reverse the document's ledger entries themselves.
func ReverseSource(ctx context.Context, q dbx.Querier, sourceType string, sourceID uuid.UUID) error {
	b := tenancy.From(ctx)
	type move struct {
		id, item, wh       uuid.UUID
		in, out, totalCost money.D
	}
	rows, err := q.Query(ctx, `
		SELECT id, item_id, warehouse_id, qty_in, qty_out, total_cost FROM stock_moves
		WHERE business_id = $1 AND source_type = $2 AND source_id = $3 ORDER BY seq DESC FOR UPDATE`, b.ID, sourceType, sourceID)
	if err != nil {
		return err
	}
	var moves []move
	for rows.Next() {
		var m move
		if err := rows.Scan(&m.id, &m.item, &m.wh, &m.in, &m.out, &m.totalCost); err != nil {
			rows.Close()
			return err
		}
		moves = append(moves, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var allow *bool
	for _, m := range moves {
		bal, err := lockBalance(ctx, q, b.ID, m.item, m.wh)
		if err != nil {
			return err
		}
		if m.out.IsPositive() {
			if _, err := q.Exec(ctx, `
				UPDATE stock_layers l SET remaining_qty = l.remaining_qty + c.qty, remaining_value = l.remaining_value + c.cost
				FROM stock_layer_consumptions c WHERE c.move_id = $1 AND c.layer_id = l.id`, m.id); err != nil {
				return err
			}
			bal.qty = bal.qty.Add(m.out)
			bal.value = bal.value.Add(m.totalCost)
		} else {
			var used bool
			if err := q.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM stock_layers l JOIN stock_layer_consumptions c ON c.layer_id = l.id WHERE l.move_id = $1)`, m.id).Scan(&used); err != nil {
				return err
			}
			if used {
				return ErrStockUsed
			}
			if bal.qty.LessThan(m.in) {
				if allow == nil {
					v, err := AllowNegativeStock(ctx, q, b.ID)
					if err != nil {
						return err
					}
					allow = &v
				}
				if !*allow {
					return ErrInsufficientStock
				}
			}
			bal.qty = bal.qty.Sub(m.in)
			bal.value = bal.value.Sub(m.totalCost)
		}
		if _, err := q.Exec(ctx, `DELETE FROM stock_moves WHERE id = $1`, m.id); err != nil {
			return err
		}
		if err := saveBalance(ctx, q, b.ID, m.item, m.wh, bal); err != nil {
			return err
		}
	}
	return nil
}

// OnHand returns the quantity and value of an item in a warehouse.
func OnHand(ctx context.Context, q dbx.Querier, itemID, warehouseID uuid.UUID) (qty, value money.D, err error) {
	qty, value = money.Zero, money.Zero
	err = q.QueryRow(ctx, `SELECT qty, value FROM stock_balances WHERE business_id = $1 AND item_id = $2 AND warehouse_id = $3`,
		tenancy.From(ctx).ID, itemID, warehouseID).Scan(&qty, &value)
	if dbx.IsNoRows(err) {
		err = nil
	}
	return
}

// CurrentUnitCost is the cost a receipt with no cost of its own (a positive
// adjustment or count difference) uses: the average cost on hand, else the
// last receipt cost.
func CurrentUnitCost(ctx context.Context, q dbx.Querier, itemID, warehouseID uuid.UUID) (money.D, error) {
	var qty, value, last money.D
	err := q.QueryRow(ctx, `SELECT qty, value, last_unit_cost FROM stock_balances WHERE business_id = $1 AND item_id = $2 AND warehouse_id = $3`,
		tenancy.From(ctx).ID, itemID, warehouseID).Scan(&qty, &value, &last)
	if dbx.IsNoRows(err) {
		// Fall back to the last cost in any warehouse, then the item's buy price.
		err = q.QueryRow(ctx, `
			SELECT COALESCE((SELECT last_unit_cost FROM stock_balances WHERE business_id = $1 AND item_id = $2 AND last_unit_cost > 0 LIMIT 1),
			                (SELECT buy_price FROM items WHERE business_id = $1 AND id = $2), 0)`, tenancy.From(ctx).ID, itemID).Scan(&last)
		return last, err
	}
	if err != nil {
		return money.Zero, err
	}
	if qty.IsPositive() && value.IsPositive() {
		return value.DivRound(qty, 4), nil
	}
	return last, nil
}
