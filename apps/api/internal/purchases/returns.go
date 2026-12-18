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
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/vat"
)

// ReturnLine returns part of a bill line. Qty is in the bill line's unit.
type ReturnLine struct {
	ID          uuid.UUID  `json:"id"`
	BillLineID  uuid.UUID  `json:"bill_line_id"`
	ItemID      *uuid.UUID `json:"item_id"`
	Description string     `json:"description"`
	Qty         money.D    `json:"qty"`
	BaseQty     money.D    `json:"base_qty"`
	DPP         money.D    `json:"dpp"`
	PPN         money.D    `json:"ppn"`
	Total       money.D    `json:"total"`
	Cost        money.D    `json:"cost"`
}

// Return is a return to supplier (debit note / nota retur) against a bill.
// It reduces the bill's balance; whatever exceeds the balance becomes a
// supplier credit (a down payment record).
type Return struct {
	ID               uuid.UUID    `json:"id"`
	Number           string       `json:"number"`
	Date             datex.Date   `json:"date"`
	SupplierID       uuid.UUID    `json:"supplier_id"`
	SupplierName     string       `json:"supplier_name"`
	BillID           uuid.UUID    `json:"bill_id"`
	BillNumber       string       `json:"bill_number"`
	WarehouseID      *uuid.UUID   `json:"warehouse_id"`
	ReturnNoteNumber string       `json:"return_note_number"`
	DPP              money.D      `json:"dpp"`
	PPN              money.D      `json:"ppn"`
	Total            money.D      `json:"total"`
	AppliedToBill    money.D      `json:"applied_to_bill"`
	DepositID        *uuid.UUID   `json:"deposit_id"`
	Memo             string       `json:"memo"`
	Status           string       `json:"status"`
	Lines            []ReturnLine `json:"lines"`
}

// CreateReturn posts a return: stock out at current cost for stocked items,
// Dr AP (and supplier credit) / Cr inventory or the line's account / Cr
// creditable PPN; the gap between billed and issued cost goes to COGS.
func CreateReturn(ctx context.Context, q dbx.Querier, r *Return) error {
	b := tenancy.From(ctx)
	f := map[string]string{}
	if r.Date.IsZero() {
		f["date"] = "required"
	}
	if r.BillID == uuid.Nil {
		f["bill_id"] = "required"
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
	if err := vat.CheckOpen(ctx, q, r.Date.Time); err != nil {
		return err
	}
	var billStatus string
	var billWarehouse *uuid.UUID
	var billDate time.Time
	var balance money.D
	var creditable bool
	if err := q.QueryRow(ctx, `SELECT supplier_id, number, status, warehouse_id, date, balance, ppn_creditable FROM purchase_bills WHERE business_id = $1 AND id = $2 FOR UPDATE`,
		b.ID, r.BillID).Scan(&r.SupplierID, &r.BillNumber, &billStatus, &billWarehouse, &billDate, &balance, &creditable); err != nil {
		return errNotOpen("bill_id")
	}
	if billStatus == "void" {
		return httpjson.Invalid(map[string]string{"bill_id": "bill_void"})
	}
	if r.Date.Before(billDate) {
		return httpjson.Invalid(map[string]string{"date": "before_bill"})
	}
	sup, err := supplier(ctx, q, r.SupplierID)
	if err != nil {
		return err
	}
	r.SupplierName = sup.Name
	if r.WarehouseID == nil {
		r.WarehouseID = billWarehouse
	}
	var err2 error
	if r.Number, err2 = numbering.Next(ctx, q, b.ID, SourceReturn, r.Date.Time); err2 != nil {
		return err2
	}
	if err := q.QueryRow(ctx, `INSERT INTO purchase_returns (business_id, number, date, supplier_id, bill_id, warehouse_id, return_note_number, memo)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, b.ID, r.Number, r.Date.Time, r.SupplierID, r.BillID, r.WarehouseID, r.ReturnNoteNumber, r.Memo).Scan(&r.ID); err != nil {
		if dbx.IsForeignKeyViolation(err) {
			return errNotOpen("warehouse_id")
		}
		return err
	}
	desc := "Retur pembelian " + r.Number + " - " + sup.Name
	var lines []ledger.Line
	r.DPP, r.PPN, r.Total = money.Zero, money.Zero, money.Zero
	returned := map[uuid.UUID]money.D{}
	for i := range r.Lines {
		l := &r.Lines[i]
		var lineType, bdesc string
		var bq, bbase, bdpp, bppn, btotal, bcost, already money.D
		var taxIDs []uuid.UUID
		var acct *uuid.UUID
		if err := q.QueryRow(ctx, `
			SELECT bl.line_type, bl.item_id, bl.account_id, bl.description, bl.qty, bl.base_qty, bl.dpp, bl.ppn, bl.total, bl.cost, bl.tax_ids,
				COALESCE((SELECT sum(rl.qty) FROM purchase_return_lines rl JOIN purchase_returns pr ON pr.id = rl.return_id
					WHERE rl.bill_line_id = bl.id AND pr.status <> 'void'), 0)
			FROM purchase_bill_lines bl WHERE bl.id = $1 AND bl.bill_id = $2`, l.BillLineID, r.BillID).
			Scan(&lineType, &l.ItemID, &acct, &bdesc, &bq, &bbase, &bdpp, &bppn, &btotal, &bcost, &taxIDs, &already); err != nil {
			return httpjson.Invalid(map[string]string{lineField(i, "bill_line_id"): "not_found"})
		}
		if lineType == LineAsset {
			return httpjson.Invalid(map[string]string{lineField(i, "bill_line_id"): "asset_line_not_returnable"})
		}
		if l.Description == "" {
			l.Description = bdesc
		}
		remaining := bq.Sub(already).Sub(returned[l.BillLineID])
		if l.Qty.IsZero() {
			l.Qty = remaining
		}
		if !l.Qty.IsPositive() {
			return httpjson.Invalid(map[string]string{lineField(i, "qty"): "must_be_positive"})
		}
		if l.Qty.GreaterThan(remaining) {
			return httpjson.Invalid(map[string]string{lineField(i, "qty"): "exceeds_billed"})
		}
		returned[l.BillLineID] = returned[l.BillLineID].Add(l.Qty)
		part := func(v money.D) money.D { return money.Round2(v.Mul(l.Qty).Div(bq)) }
		l.BaseQty = bbase.Mul(l.Qty).DivRound(bq, 4)
		l.DPP, l.PPN, l.Total, l.Cost = part(bdpp), part(bppn), part(btotal), part(bcost)
		if l.Qty.Equal(bq) {
			l.DPP, l.PPN, l.Total, l.Cost = bdpp, bppn, btotal, bcost
		}
		if err := q.QueryRow(ctx, `INSERT INTO purchase_return_lines (return_id, business_id, line_no, bill_line_id, item_id, description, qty, base_qty, dpp, ppn, total, cost)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`, r.ID, b.ID, i+1, l.BillLineID, l.ItemID, l.Description, l.Qty, l.BaseQty,
			l.DPP, l.PPN, l.Total, l.Cost).Scan(&l.ID); err != nil {
			return err
		}
		r.DPP, r.PPN, r.Total = r.DPP.Add(l.DPP), r.PPN.Add(l.PPN), r.Total.Add(l.Total)
		// Creditable tax returned: the part of the total that was not cost.
		if taxBack := l.Total.Sub(l.Cost); !taxBack.IsZero() {
			rows, err := loadTaxRows(ctx, q, taxIDs)
			if err != nil {
				return err
			}
			t, ok := ppnTax(taxIDs, rows)
			if !ok {
				return httpjson.Conflict("tax_account_missing", "the bill line has no PPN tax to reverse")
			}
			ta, err := tax.PurchaseAccount(ctx, q, t)
			if err != nil {
				return err
			}
			lines = append(lines, ledger.Cr(ta, taxBack, desc))
		}
		var it *itemRow
		if l.ItemID != nil {
			x, err := items.Get(ctx, q, *l.ItemID)
			if err != nil {
				return err
			}
			it = &x
		}
		if it != nil && items.IsStocked(*it) {
			wh := r.WarehouseID
			if wh == nil {
				d, err := inventory.DefaultWarehouse(ctx, q)
				if err != nil {
					return err
				}
				wh = &d
			}
			issued, err := inventory.Issue(ctx, q, inventory.IssueInput{ItemID: *l.ItemID, WarehouseID: *wh, Date: r.Date.Time, Qty: l.BaseQty,
				Source: inventory.Source{SourceType: SourceReturn, SourceID: r.ID, SourceLineID: &l.ID, SourceNumber: r.Number}})
			if err != nil {
				return err
			}
			inv, err := items.InventoryAccount(ctx, q, *it)
			if err != nil {
				return err
			}
			lines = append(lines, ledger.Cr(inv, issued, desc))
			if diff := l.Cost.Sub(issued); !diff.IsZero() {
				cogs, err := items.COGSAccount(ctx, q, *it)
				if err != nil {
					return err
				}
				lines = append(lines, ledger.Cr(cogs, diff, desc+" (selisih harga)"))
			}
		} else {
			if acct == nil {
				return httpjson.Conflict("account_missing", "the bill line has no account")
			}
			lines = append(lines, ledger.Cr(*acct, l.Cost, desc))
		}
	}
	r.AppliedToBill = r.Total
	if r.AppliedToBill.GreaterThan(balance) {
		r.AppliedToBill = balance
	}
	if r.AppliedToBill.IsNegative() {
		r.AppliedToBill = money.Zero
	}
	ap, err := apAccount(ctx, q, sup)
	if err != nil {
		return err
	}
	lines = append(lines, ledger.Dr(ap, r.AppliedToBill, desc).WithContact(&r.SupplierID))
	if credit := r.Total.Sub(r.AppliedToBill); credit.IsPositive() {
		dep, err := ledger.Mapped(ctx, q, "purchase_deposit")
		if err != nil {
			return err
		}
		lines = append(lines, ledger.Dr(dep, credit, desc+" (kredit pemasok)").WithContact(&r.SupplierID))
		number, err := numbering.Next(ctx, q, b.ID, SourceDeposit, r.Date.Time)
		if err != nil {
			return err
		}
		var depID uuid.UUID
		if err := q.QueryRow(ctx, `INSERT INTO purchase_deposits (business_id, number, date, supplier_id, return_id, amount, memo)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, b.ID, number, r.Date.Time, r.SupplierID, r.ID, credit, "Kredit dari retur "+r.Number).Scan(&depID); err != nil {
			return err
		}
		r.DepositID = &depID
	}
	if _, err := q.Exec(ctx, `UPDATE purchase_returns SET dpp=$2, ppn=$3, total=$4, applied_to_bill=$5 WHERE id=$1`, r.ID, r.DPP, r.PPN, r.Total, r.AppliedToBill); err != nil {
		return err
	}
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: r.Date.Time, SourceType: SourceReturn, SourceID: &r.ID, SourceNumber: r.Number, Memo: desc, Lines: lines}); err != nil {
		return err
	}
	if err := refreshReturned(ctx, q, r.BillID); err != nil {
		return err
	}
	r.Status = "posted"
	return audit.Record(ctx, q, audit.Entry{Action: "create", Entity: SourceReturn, EntityID: r.ID, Summary: r.Number + " Rp" + r.Total.StringFixed(0)})
}

func refreshReturned(ctx context.Context, q dbx.Querier, billID uuid.UUID) error {
	if _, err := q.Exec(ctx, `
		UPDATE purchase_bill_lines bl SET qty_returned = COALESCE((SELECT sum(rl.qty) FROM purchase_return_lines rl JOIN purchase_returns pr ON pr.id = rl.return_id
			WHERE rl.bill_line_id = bl.id AND pr.status <> 'void'), 0) WHERE bl.bill_id = $1`, billID); err != nil {
		return err
	}
	return refreshBill(ctx, q, billID)
}

// VoidReturn reverses a return.
func VoidReturn(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	var number, status string
	var date time.Time
	var billID uuid.UUID
	if err := q.QueryRow(ctx, `SELECT number, status, date, bill_id FROM purchase_returns WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, id).
		Scan(&number, &status, &date, &billID); err != nil {
		return httpjson.ErrNotFound
	}
	if status == "void" {
		return errVoid
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	dep, applied, err := depositOfPayment(ctx, q, "return_id", id)
	if err != nil {
		return err
	}
	if dep != nil {
		if applied.IsPositive() {
			return httpjson.Conflict("deposit_applied", "the supplier credit from this return has been applied; remove those applications first")
		}
		if _, err := q.Exec(ctx, `UPDATE purchase_deposits SET status = 'void', updated_at = now() WHERE id = $1`, *dep); err != nil {
			return err
		}
	}
	if err := inventory.ReverseSource(ctx, q, SourceReturn, id); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceReturn, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE purchase_returns SET status = 'void', updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	if err := refreshReturned(ctx, q, billID); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: SourceReturn, EntityID: id, Summary: number})
}

// GetReturn loads a return with its lines.
func GetReturn(ctx context.Context, q dbx.Querier, id uuid.UUID) (Return, error) {
	r := Return{ID: id, Lines: []ReturnLine{}}
	err := q.QueryRow(ctx, `
		SELECT r.number, r.date, r.supplier_id, c.name, r.bill_id, b.number, r.warehouse_id, r.return_note_number, r.dpp, r.ppn, r.total, r.applied_to_bill, r.memo, r.status
		FROM purchase_returns r JOIN contacts c ON c.id = r.supplier_id JOIN purchase_bills b ON b.id = r.bill_id WHERE r.business_id = $1 AND r.id = $2`,
		tenancy.From(ctx).ID, id).Scan(&r.Number, &r.Date.Time, &r.SupplierID, &r.SupplierName, &r.BillID, &r.BillNumber, &r.WarehouseID, &r.ReturnNoteNumber,
		&r.DPP, &r.PPN, &r.Total, &r.AppliedToBill, &r.Memo, &r.Status)
	if dbx.IsNoRows(err) {
		return r, httpjson.ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if r.DepositID, _, err = depositOfPayment(ctx, q, "return_id", id); err != nil {
		return r, err
	}
	rows, err := q.Query(ctx, `SELECT id, bill_line_id, item_id, description, qty, base_qty, dpp, ppn, total, cost FROM purchase_return_lines WHERE return_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var l ReturnLine
		if err := rows.Scan(&l.ID, &l.BillLineID, &l.ItemID, &l.Description, &l.Qty, &l.BaseQty, &l.DPP, &l.PPN, &l.Total, &l.Cost); err != nil {
			return r, err
		}
		r.Lines = append(r.Lines, l)
	}
	return r, rows.Err()
}
