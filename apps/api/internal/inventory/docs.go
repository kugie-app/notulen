package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/items"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Source types of the stock documents this package owns.
const (
	SourceAdjustment = "stock_adjustment"
	SourceTransfer   = "stock_transfer"
	SourceCount      = "stock_count"
)

// itemValue is a value moved for an item, signed (+ into stock).
type itemValue struct {
	itemID uuid.UUID
	value  money.D
}

// inventoryLines builds Dr inventory (per item account) / Cr offset lines for
// signed values; negative values flip sides in ledger.Normalize.
func inventoryLines(ctx context.Context, q dbx.Querier, vals []itemValue, offset uuid.UUID, desc string) ([]ledger.Line, error) {
	byAcct := map[uuid.UUID]money.D{}
	var order []uuid.UUID
	total := money.Zero
	for _, v := range vals {
		it, err := items.Get(ctx, q, v.itemID)
		if err != nil {
			return nil, err
		}
		acct, err := items.InventoryAccount(ctx, q, it)
		if err != nil {
			return nil, err
		}
		if _, ok := byAcct[acct]; !ok {
			order = append(order, acct)
			byAcct[acct] = money.Zero
		}
		byAcct[acct] = byAcct[acct].Add(v.value)
		total = total.Add(v.value)
	}
	lines := make([]ledger.Line, 0, len(order)+1)
	for _, a := range order {
		lines = append(lines, ledger.Dr(a, byAcct[a], desc))
	}
	lines = append(lines, ledger.Cr(offset, total, desc))
	return lines, nil
}

func offsetAccount(ctx context.Context, q dbx.Querier, id *uuid.UUID) (uuid.UUID, error) {
	if id == nil {
		return ledger.Mapped(ctx, q, "inventory_adjustment")
	}
	a, err := sqlc.New(q).GetAccount(ctx, sqlc.GetAccountParams{BusinessID: tenancy.From(ctx).ID, ID: *id})
	if err != nil || a.IsHeader || a.IsArchived {
		return uuid.Nil, httpjson.Invalid(map[string]string{"account_id": "invalid_account"})
	}
	return a.ID, nil
}

// adjust moves qty (signed) of an item in a warehouse at unitCost (for
// additions; zero means the current cost) and returns the signed value.
func adjust(ctx context.Context, q dbx.Querier, itemID, wh uuid.UUID, date time.Time, qty, unitCost money.D, src Source) (money.D, error) {
	if qty.IsPositive() {
		if unitCost.IsZero() {
			c, err := CurrentUnitCost(ctx, q, itemID, wh)
			if err != nil {
				return money.Zero, err
			}
			unitCost = c
		}
		total := money.Round2(qty.Mul(unitCost))
		return total, Receive(ctx, q, ReceiveInput{ItemID: itemID, WarehouseID: wh, Date: date, Qty: qty, UnitCost: unitCost, Source: src})
	}
	cost, err := Issue(ctx, q, IssueInput{ItemID: itemID, WarehouseID: wh, Date: date, Qty: qty.Neg(), Source: src})
	return cost.Neg(), err
}

// --- adjustments ---

// AdjustmentLine is a line of a manual stock adjustment. Qty is signed:
// positive adds stock (at UnitCost, or the current cost if zero), negative
// removes it at FIFO/average cost.
type AdjustmentLine struct {
	ID          uuid.UUID `json:"id"`
	ItemID      uuid.UUID `json:"item_id"`
	Qty         money.D   `json:"qty"`
	UnitCost    money.D   `json:"unit_cost"`
	TotalCost   money.D   `json:"total_cost"`
	Description string    `json:"description"`
}

// Adjustment is a manual stock adjustment with a reason.
type Adjustment struct {
	ID          uuid.UUID        `json:"id"`
	Number      string           `json:"number"`
	Date        datex.Date       `json:"date"`
	WarehouseID uuid.UUID        `json:"warehouse_id"`
	Reason      string           `json:"reason"`
	AccountID   *uuid.UUID       `json:"account_id"`
	Memo        string           `json:"memo"`
	Status      string           `json:"status"`
	Lines       []AdjustmentLine `json:"lines"`
}

func (a *Adjustment) validate() error {
	f := map[string]string{}
	if a.Date.IsZero() {
		f["date"] = "required"
	}
	if a.WarehouseID == uuid.Nil {
		f["warehouse_id"] = "required"
	}
	if len(a.Lines) == 0 {
		f["lines"] = "required"
	}
	for i, l := range a.Lines {
		if l.Qty.IsZero() {
			f[fmt.Sprintf("lines.%d.qty", i)] = "required"
		}
		if l.UnitCost.IsNegative() {
			f[fmt.Sprintf("lines.%d.unit_cost", i)] = "negative"
		}
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	return nil
}

// SaveAdjustment creates (a.ID == Nil) or replaces an adjustment, moves the
// stock and posts Dr inventory / Cr inventory_adjustment (or the reverse).
func SaveAdjustment(ctx context.Context, q dbx.Querier, a *Adjustment) error {
	if err := a.validate(); err != nil {
		return err
	}
	if err := tenancy.CheckLockDate(ctx, a.Date.Time); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	if err := checkWarehouse(ctx, q, b.ID, a.WarehouseID); err != nil {
		return err
	}
	offset, err := offsetAccount(ctx, q, a.AccountID)
	if err != nil {
		return err
	}
	action := "create"
	if a.ID == uuid.Nil {
		if a.Number, err = numbering.Next(ctx, q, b.ID, SourceAdjustment, a.Date.Time); err != nil {
			return err
		}
		if err := q.QueryRow(ctx, `
			INSERT INTO stock_adjustments (business_id, number, date, warehouse_id, reason, account_id, memo)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, b.ID, a.Number, a.Date.Time, a.WarehouseID, a.Reason, a.AccountID, a.Memo).Scan(&a.ID); err != nil {
			return err
		}
	} else {
		action = "update"
		var oldDate time.Time
		var status string
		if err := q.QueryRow(ctx, `SELECT number, date, status FROM stock_adjustments WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, a.ID).
			Scan(&a.Number, &oldDate, &status); err != nil {
			if dbx.IsNoRows(err) {
				return httpjson.ErrNotFound
			}
			return err
		}
		if status == "void" {
			return httpjson.Conflict("document_void", "this document is void")
		}
		if err := tenancy.CheckLockDate(ctx, oldDate); err != nil {
			return err
		}
		if err := ReverseSource(ctx, q, SourceAdjustment, a.ID); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `UPDATE stock_adjustments SET date=$3, warehouse_id=$4, reason=$5, account_id=$6, memo=$7, updated_at=now() WHERE business_id=$1 AND id=$2`,
			b.ID, a.ID, a.Date.Time, a.WarehouseID, a.Reason, a.AccountID, a.Memo); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `DELETE FROM stock_adjustment_lines WHERE adjustment_id = $1`, a.ID); err != nil {
			return err
		}
	}
	vals := make([]itemValue, 0, len(a.Lines))
	for i := range a.Lines {
		l := &a.Lines[i]
		l.Qty = l.Qty.Round(4)
		if err := q.QueryRow(ctx, `INSERT INTO stock_adjustment_lines (adjustment_id, business_id, line_no, item_id, qty, unit_cost, description)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, a.ID, b.ID, i+1, l.ItemID, l.Qty, l.UnitCost, l.Description).Scan(&l.ID); err != nil {
			if dbx.IsForeignKeyViolation(err) {
				return httpjson.Invalid(map[string]string{fmt.Sprintf("lines.%d.item_id", i): "not_found"})
			}
			return err
		}
		v, err := adjust(ctx, q, l.ItemID, a.WarehouseID, a.Date.Time, l.Qty, l.UnitCost,
			Source{SourceType: SourceAdjustment, SourceID: a.ID, SourceLineID: &l.ID, SourceNumber: a.Number})
		if err != nil {
			return err
		}
		l.TotalCost = v
		if _, err := q.Exec(ctx, `UPDATE stock_adjustment_lines SET total_cost = $2 WHERE id = $1`, l.ID, v); err != nil {
			return err
		}
		vals = append(vals, itemValue{l.ItemID, v})
	}
	desc := "Penyesuaian persediaan"
	if a.Reason != "" {
		desc += ": " + a.Reason
	}
	lines, err := inventoryLines(ctx, q, vals, offset, desc)
	if err != nil {
		return err
	}
	if _, err := ledger.Repost(ctx, q, ledger.Entry{Date: a.Date.Time, SourceType: SourceAdjustment, SourceID: &a.ID, SourceNumber: a.Number,
		Memo: desc, Lines: lines}); err != nil {
		return err
	}
	a.Status = "posted"
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: SourceAdjustment, EntityID: a.ID, Summary: a.Number})
}

// GetAdjustment loads an adjustment with its lines.
func GetAdjustment(ctx context.Context, q dbx.Querier, id uuid.UUID) (Adjustment, error) {
	a := Adjustment{ID: id, Lines: []AdjustmentLine{}}
	err := q.QueryRow(ctx, `SELECT number, date, warehouse_id, reason, account_id, memo, status FROM stock_adjustments WHERE business_id = $1 AND id = $2`,
		tenancy.From(ctx).ID, id).Scan(&a.Number, &a.Date.Time, &a.WarehouseID, &a.Reason, &a.AccountID, &a.Memo, &a.Status)
	if dbx.IsNoRows(err) {
		return a, httpjson.ErrNotFound
	}
	if err != nil {
		return a, err
	}
	rows, err := q.Query(ctx, `SELECT id, item_id, qty, unit_cost, total_cost, description FROM stock_adjustment_lines WHERE adjustment_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var l AdjustmentLine
		if err := rows.Scan(&l.ID, &l.ItemID, &l.Qty, &l.UnitCost, &l.TotalCost, &l.Description); err != nil {
			return a, err
		}
		a.Lines = append(a.Lines, l)
	}
	return a, rows.Err()
}

// voidDoc reverses a stock document's moves and journal entries and marks it void.
func voidDoc(ctx context.Context, q dbx.Querier, table, sourceType string, id uuid.UUID) error {
	b := tenancy.From(ctx)
	var number, status string
	var date time.Time
	if err := q.QueryRow(ctx, `SELECT number, date, status FROM `+table+` WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, id).
		Scan(&number, &date, &status); err != nil {
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		return err
	}
	if status == "void" {
		return httpjson.Conflict("document_void", "this document is already void")
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	if err := ReverseSource(ctx, q, sourceType, id); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, sourceType, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE `+table+` SET status = 'void', updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: sourceType, EntityID: id, Summary: number})
}

// VoidAdjustment reverses an adjustment.
func VoidAdjustment(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	return voidDoc(ctx, q, "stock_adjustments", SourceAdjustment, id)
}

// --- transfers ---

// TransferLine is an item moved between warehouses.
type TransferLine struct {
	ID          uuid.UUID `json:"id"`
	ItemID      uuid.UUID `json:"item_id"`
	Qty         money.D   `json:"qty"`
	TotalCost   money.D   `json:"total_cost"`
	Description string    `json:"description"`
}

// Transfer moves stock between warehouses through inventory in transit:
// sending posts Dr inventory_in_transit / Cr inventory, receiving posts
// Dr inventory / Cr inventory_in_transit, both at the issued cost.
type Transfer struct {
	ID              uuid.UUID      `json:"id"`
	Number          string         `json:"number"`
	Date            datex.Date     `json:"date"`
	FromWarehouseID uuid.UUID      `json:"from_warehouse_id"`
	ToWarehouseID   uuid.UUID      `json:"to_warehouse_id"`
	ReceivedDate    datex.Date     `json:"received_date"`
	Memo            string         `json:"memo"`
	Status          string         `json:"status"`
	Lines           []TransferLine `json:"lines"`
}

// CreateTransfer sends the goods. If receivedDate is non-zero the transfer
// is received at once.
func CreateTransfer(ctx context.Context, q dbx.Querier, t *Transfer, receivedDate time.Time) error {
	if err := validateTransfer(ctx, q, t); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	var err error
	if t.Number, err = numbering.Next(ctx, q, b.ID, SourceTransfer, t.Date.Time); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `INSERT INTO stock_transfers (business_id, number, date, from_warehouse_id, to_warehouse_id, memo)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, b.ID, t.Number, t.Date.Time, t.FromWarehouseID, t.ToWarehouseID, t.Memo).Scan(&t.ID); err != nil {
		return err
	}
	if err := sendTransfer(ctx, q, t); err != nil {
		return err
	}
	t.Status = "in_transit"
	if err := audit.Record(ctx, q, audit.Entry{Action: "create", Entity: SourceTransfer, EntityID: t.ID, Summary: t.Number}); err != nil {
		return err
	}
	if !receivedDate.IsZero() {
		return ReceiveTransfer(ctx, q, t.ID, receivedDate)
	}
	return nil
}

// UpdateTransfer replaces a transfer that is still in transit: the goods are
// put back in the source warehouse (stock moves and journal reversed) and
// sent again with the new date, warehouses and lines.
func UpdateTransfer(ctx context.Context, q dbx.Querier, t *Transfer) error {
	if err := validateTransfer(ctx, q, t); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	var status string
	var oldDate time.Time
	if err := q.QueryRow(ctx, `SELECT number, date, status FROM stock_transfers WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, t.ID).
		Scan(&t.Number, &oldDate, &status); err != nil {
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		return err
	}
	if status != "in_transit" {
		return httpjson.Conflict("not_in_transit", "only a transfer that is still in transit can be edited")
	}
	if err := tenancy.CheckLockDate(ctx, oldDate); err != nil {
		return err
	}
	if err := ReverseSource(ctx, q, SourceTransfer, t.ID); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceTransfer, t.ID); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `DELETE FROM stock_transfer_lines WHERE transfer_id = $1`, t.ID); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE stock_transfers SET date = $3, from_warehouse_id = $4, to_warehouse_id = $5, memo = $6, updated_at = now()
		WHERE business_id = $1 AND id = $2`, b.ID, t.ID, t.Date.Time, t.FromWarehouseID, t.ToWarehouseID, t.Memo); err != nil {
		return err
	}
	if err := sendTransfer(ctx, q, t); err != nil {
		return err
	}
	t.Status = "in_transit"
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: SourceTransfer, EntityID: t.ID, Summary: t.Number})
}

func validateTransfer(ctx context.Context, q dbx.Querier, t *Transfer) error {
	f := map[string]string{}
	if t.Date.IsZero() {
		f["date"] = "required"
	}
	if t.FromWarehouseID == t.ToWarehouseID {
		f["to_warehouse_id"] = "same_warehouse"
	}
	if len(t.Lines) == 0 {
		f["lines"] = "required"
	}
	for i, l := range t.Lines {
		if !l.Qty.IsPositive() {
			f[fmt.Sprintf("lines.%d.qty", i)] = "must_be_positive"
		}
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, t.Date.Time); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	for _, wh := range []uuid.UUID{t.FromWarehouseID, t.ToWarehouseID} {
		if err := checkWarehouse(ctx, q, b.ID, wh); err != nil {
			return err
		}
	}
	return nil
}

// sendTransfer writes the lines of t (header already saved), issues them
// from the source warehouse and posts Dr in transit / Cr inventory.
func sendTransfer(ctx context.Context, q dbx.Querier, t *Transfer) error {
	b := tenancy.From(ctx)
	transit, err := ledger.Mapped(ctx, q, "inventory_in_transit")
	if err != nil {
		return err
	}
	vals := make([]itemValue, 0, len(t.Lines))
	for i := range t.Lines {
		l := &t.Lines[i]
		l.Qty = l.Qty.Round(4)
		if err := q.QueryRow(ctx, `INSERT INTO stock_transfer_lines (transfer_id, business_id, line_no, item_id, qty, description)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, t.ID, b.ID, i+1, l.ItemID, l.Qty, l.Description).Scan(&l.ID); err != nil {
			if dbx.IsForeignKeyViolation(err) {
				return httpjson.Invalid(map[string]string{fmt.Sprintf("lines.%d.item_id", i): "not_found"})
			}
			return err
		}
		cost, err := Issue(ctx, q, IssueInput{ItemID: l.ItemID, WarehouseID: t.FromWarehouseID, Date: t.Date.Time, Qty: l.Qty,
			Source: Source{SourceType: SourceTransfer, SourceID: t.ID, SourceLineID: &l.ID, SourceNumber: t.Number}})
		if err != nil {
			return err
		}
		l.TotalCost = cost
		if _, err := q.Exec(ctx, `UPDATE stock_transfer_lines SET total_cost = $2 WHERE id = $1`, l.ID, cost); err != nil {
			return err
		}
		vals = append(vals, itemValue{l.ItemID, cost.Neg()})
	}
	// Dr in transit / Cr inventory: the negative values credit inventory.
	lines, err := inventoryLines(ctx, q, vals, transit, "Transfer gudang "+t.Number)
	if err != nil {
		return err
	}
	_, err = ledger.Post(ctx, q, ledger.Entry{Date: t.Date.Time, SourceType: SourceTransfer, SourceID: &t.ID, SourceNumber: t.Number,
		Memo: "Transfer gudang (kirim)", Lines: lines})
	return err
}

// ReceiveTransfer puts an in-transit transfer into the destination warehouse.
func ReceiveTransfer(ctx context.Context, q dbx.Querier, id uuid.UUID, date time.Time) error {
	t, err := GetTransfer(ctx, q, id)
	if err != nil {
		return err
	}
	if t.Status != "in_transit" {
		return httpjson.Conflict("not_in_transit", "this transfer is not in transit")
	}
	if date.Before(t.Date.Time) {
		return httpjson.Invalid(map[string]string{"received_date": "before_transfer_date"})
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	transit, err := ledger.Mapped(ctx, q, "inventory_in_transit")
	if err != nil {
		return err
	}
	vals := make([]itemValue, 0, len(t.Lines))
	for _, l := range t.Lines {
		lineID := l.ID
		if err := Receive(ctx, q, ReceiveInput{ItemID: l.ItemID, WarehouseID: t.ToWarehouseID, Date: date, Qty: l.Qty, TotalCost: l.TotalCost,
			Source: Source{SourceType: SourceTransfer, SourceID: t.ID, SourceLineID: &lineID, SourceNumber: t.Number}}); err != nil {
			return err
		}
		vals = append(vals, itemValue{l.ItemID, l.TotalCost})
	}
	lines, err := inventoryLines(ctx, q, vals, transit, "Transfer gudang "+t.Number)
	if err != nil {
		return err
	}
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: date, SourceType: SourceTransfer, SourceID: &t.ID, SourceNumber: t.Number,
		Memo: "Transfer gudang (terima)", Lines: lines}); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE stock_transfers SET status = 'received', received_date = $2, updated_at = now() WHERE id = $1`, id, date); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "receive", Entity: SourceTransfer, EntityID: id, Summary: t.Number})
}

// GetTransfer loads a transfer with its lines.
func GetTransfer(ctx context.Context, q dbx.Querier, id uuid.UUID) (Transfer, error) {
	t := Transfer{ID: id, Lines: []TransferLine{}}
	var recv *time.Time
	err := q.QueryRow(ctx, `SELECT number, date, from_warehouse_id, to_warehouse_id, received_date, memo, status FROM stock_transfers WHERE business_id = $1 AND id = $2`,
		tenancy.From(ctx).ID, id).Scan(&t.Number, &t.Date.Time, &t.FromWarehouseID, &t.ToWarehouseID, &recv, &t.Memo, &t.Status)
	if dbx.IsNoRows(err) {
		return t, httpjson.ErrNotFound
	}
	if err != nil {
		return t, err
	}
	if recv != nil {
		t.ReceivedDate = datex.Of(*recv)
	}
	rows, err := q.Query(ctx, `SELECT id, item_id, qty, total_cost, description FROM stock_transfer_lines WHERE transfer_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	for rows.Next() {
		var l TransferLine
		if err := rows.Scan(&l.ID, &l.ItemID, &l.Qty, &l.TotalCost, &l.Description); err != nil {
			return t, err
		}
		t.Lines = append(t.Lines, l)
	}
	return t, rows.Err()
}

// VoidTransfer reverses both legs of a transfer.
func VoidTransfer(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	return voidDoc(ctx, q, "stock_transfers", SourceTransfer, id)
}

// --- stock counts ---

// CountLine is a counted item.
type CountLine struct {
	ID          uuid.UUID `json:"id"`
	ItemID      uuid.UUID `json:"item_id"`
	CountedQty  money.D   `json:"counted_qty"`
	BookQty     money.D   `json:"book_qty"`
	DiffQty     money.D   `json:"diff_qty"`
	TotalCost   money.D   `json:"total_cost"`
	Description string    `json:"description"`
}

// Count is a stock count (stock opname). A draft holds counted quantities;
// PostCount compares them with the book quantity and adjusts the difference
// against inventory_adjustment (or AccountID).
type Count struct {
	ID          uuid.UUID   `json:"id"`
	Number      string      `json:"number"`
	Date        datex.Date  `json:"date"`
	WarehouseID uuid.UUID   `json:"warehouse_id"`
	AccountID   *uuid.UUID  `json:"account_id"`
	Memo        string      `json:"memo"`
	Status      string      `json:"status"`
	Lines       []CountLine `json:"lines"`
}

// SaveCount creates (c.ID == Nil) or replaces a draft count.
func SaveCount(ctx context.Context, q dbx.Querier, c *Count) error {
	f := map[string]string{}
	if c.Date.IsZero() {
		f["date"] = "required"
	}
	seen := map[uuid.UUID]bool{}
	for i, l := range c.Lines {
		if l.CountedQty.IsNegative() {
			f[fmt.Sprintf("lines.%d.counted_qty", i)] = "negative"
		}
		if seen[l.ItemID] {
			f[fmt.Sprintf("lines.%d.item_id", i)] = "duplicate_item"
		}
		seen[l.ItemID] = true
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	b := tenancy.From(ctx)
	if err := checkWarehouse(ctx, q, b.ID, c.WarehouseID); err != nil {
		return err
	}
	if c.AccountID != nil {
		if _, err := offsetAccount(ctx, q, c.AccountID); err != nil {
			return err
		}
	}
	action := "create"
	if c.ID == uuid.Nil {
		var err error
		if c.Number, err = numbering.Next(ctx, q, b.ID, SourceCount, c.Date.Time); err != nil {
			return err
		}
		if err := q.QueryRow(ctx, `INSERT INTO stock_counts (business_id, number, date, warehouse_id, account_id, memo)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, b.ID, c.Number, c.Date.Time, c.WarehouseID, c.AccountID, c.Memo).Scan(&c.ID); err != nil {
			return err
		}
	} else {
		action = "update"
		var status string
		if err := q.QueryRow(ctx, `SELECT number, status FROM stock_counts WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, c.ID).Scan(&c.Number, &status); err != nil {
			if dbx.IsNoRows(err) {
				return httpjson.ErrNotFound
			}
			return err
		}
		if status != "draft" {
			return httpjson.Conflict("count_not_draft", "only a draft stock count can be edited")
		}
		if _, err := q.Exec(ctx, `UPDATE stock_counts SET date=$3, warehouse_id=$4, account_id=$5, memo=$6, updated_at=now() WHERE business_id=$1 AND id=$2`,
			b.ID, c.ID, c.Date.Time, c.WarehouseID, c.AccountID, c.Memo); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `DELETE FROM stock_count_lines WHERE count_id = $1`, c.ID); err != nil {
			return err
		}
	}
	for i := range c.Lines {
		l := &c.Lines[i]
		if err := q.QueryRow(ctx, `INSERT INTO stock_count_lines (count_id, business_id, line_no, item_id, counted_qty, description)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, c.ID, b.ID, i+1, l.ItemID, l.CountedQty.Round(4), l.Description).Scan(&l.ID); err != nil {
			if dbx.IsForeignKeyViolation(err) {
				return httpjson.Invalid(map[string]string{fmt.Sprintf("lines.%d.item_id", i): "not_found"})
			}
			return err
		}
	}
	c.Status = "draft"
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: SourceCount, EntityID: c.ID, Summary: c.Number})
}

// PostCount books the differences between counted and book quantities.
func PostCount(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	c, err := GetCount(ctx, q, id)
	if err != nil {
		return err
	}
	if c.Status != "draft" {
		return httpjson.Conflict("count_not_draft", "this stock count is already posted")
	}
	if len(c.Lines) == 0 {
		return httpjson.Invalid(map[string]string{"lines": "required"})
	}
	if err := tenancy.CheckLockDate(ctx, c.Date.Time); err != nil {
		return err
	}
	offset, err := offsetAccount(ctx, q, c.AccountID)
	if err != nil {
		return err
	}
	var vals []itemValue
	for _, l := range c.Lines {
		if _, err := loadItem(ctx, q, tenancy.From(ctx).ID, l.ItemID); err != nil {
			return err
		}
		book, _, err := OnHand(ctx, q, l.ItemID, c.WarehouseID)
		if err != nil {
			return err
		}
		diff := l.CountedQty.Sub(book)
		v := money.Zero
		if !diff.IsZero() {
			lineID := l.ID
			v, err = adjust(ctx, q, l.ItemID, c.WarehouseID, c.Date.Time, diff, money.Zero,
				Source{SourceType: SourceCount, SourceID: c.ID, SourceLineID: &lineID, SourceNumber: c.Number})
			if err != nil {
				return err
			}
			vals = append(vals, itemValue{l.ItemID, v})
		}
		if _, err := q.Exec(ctx, `UPDATE stock_count_lines SET book_qty = $2, diff_qty = $3, total_cost = $4 WHERE id = $1`, l.ID, book, diff, v); err != nil {
			return err
		}
	}
	if len(vals) > 0 {
		lines, err := inventoryLines(ctx, q, vals, offset, "Stock opname "+c.Number)
		if err != nil {
			return err
		}
		if _, err := ledger.Post(ctx, q, ledger.Entry{Date: c.Date.Time, SourceType: SourceCount, SourceID: &c.ID, SourceNumber: c.Number,
			Memo: "Stock opname", Lines: lines}); err != nil {
			return err
		}
	}
	if _, err := q.Exec(ctx, `UPDATE stock_counts SET status = 'posted', posted_at = now(), updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "post", Entity: SourceCount, EntityID: id, Summary: c.Number})
}

// GetCount loads a count with its lines.
func GetCount(ctx context.Context, q dbx.Querier, id uuid.UUID) (Count, error) {
	c := Count{ID: id, Lines: []CountLine{}}
	err := q.QueryRow(ctx, `SELECT number, date, warehouse_id, account_id, memo, status FROM stock_counts WHERE business_id = $1 AND id = $2`,
		tenancy.From(ctx).ID, id).Scan(&c.Number, &c.Date.Time, &c.WarehouseID, &c.AccountID, &c.Memo, &c.Status)
	if dbx.IsNoRows(err) {
		return c, httpjson.ErrNotFound
	}
	if err != nil {
		return c, err
	}
	rows, err := q.Query(ctx, `SELECT id, item_id, counted_qty, book_qty, diff_qty, total_cost, description FROM stock_count_lines WHERE count_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var l CountLine
		if err := rows.Scan(&l.ID, &l.ItemID, &l.CountedQty, &l.BookQty, &l.DiffQty, &l.TotalCost, &l.Description); err != nil {
			return c, err
		}
		c.Lines = append(c.Lines, l)
	}
	return c, rows.Err()
}

// VoidCount reverses a posted count, or voids a draft.
func VoidCount(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	return voidDoc(ctx, q, "stock_counts", SourceCount, id)
}
