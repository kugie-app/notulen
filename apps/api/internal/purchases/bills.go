package purchases

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/assets"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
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

// BillLine is a bill line. LineType is item, account or asset (inferred
// when empty). A line with ReceiptLineID bills received goods; a line with
// only OrderLineID bills (and, for stock, receives) an order line directly.
// Qty, unit, price, discount and taxes default from the receipt or order
// line when left empty. AccountID on an item line overrides the expense
// account of a non-stock item; on output it is the account the line debited.
type BillLine struct {
	ID              uuid.UUID    `json:"id"`
	LineType        string       `json:"line_type"`
	ItemID          *uuid.UUID   `json:"item_id"`
	AccountID       *uuid.UUID   `json:"account_id"`
	AssetCategoryID *uuid.UUID   `json:"asset_category_id"`
	AssetName       string       `json:"asset_name"`
	AssetID         *uuid.UUID   `json:"asset_id"`
	OrderLineID     *uuid.UUID   `json:"order_line_id"`
	ReceiptLineID   *uuid.UUID   `json:"receipt_line_id"`
	Description     string       `json:"description"`
	Qty             money.D      `json:"qty"`
	UnitID          *uuid.UUID   `json:"unit_id"`
	BaseQty         money.D      `json:"base_qty"`
	UnitPrice       money.D      `json:"unit_price"`
	Discount        tax.Discount `json:"discount"`
	TaxIDs          []uuid.UUID  `json:"tax_ids"`
	TaxGroupID      *uuid.UUID   `json:"tax_group_id,omitempty"`
	DPP             money.D      `json:"dpp"`
	PPN             money.D      `json:"ppn"`
	PPnBM           money.D      `json:"ppnbm"`
	Total           money.D      `json:"total"`
	Cost            money.D      `json:"cost"`
	GRNIAmount      money.D      `json:"grni_amount"`
	QtyReturned     money.D      `json:"qty_returned"`
}

// Withholding is PPh withheld from the supplier on a bill, with our
// withholding slip (bukti potong) number and date.
type Withholding struct {
	ID     uuid.UUID `json:"id"`
	BillID uuid.UUID `json:"bill_id"`
	// PaymentID is the payment that withheld it; nil when the bill did.
	PaymentID  *uuid.UUID `json:"payment_id"`
	TaxID      uuid.UUID  `json:"tax_id"`
	Kind       string     `json:"kind"`
	ObjectCode string     `json:"object_code"`
	ObjectName string     `json:"object_name"`
	Rate       money.D    `json:"rate"`
	Base       money.D    `json:"base"`
	Amount     money.D    `json:"amount"`
	SlipNumber string     `json:"slip_number"`
	SlipDate   datex.Date `json:"slip_date"`
}

// Bill is a supplier bill (faktur pembelian).
type Bill struct {
	ID                    uuid.UUID       `json:"id"`
	Number                string          `json:"number"`
	Date                  datex.Date      `json:"date"`
	DueDate               datex.Date      `json:"due_date"`
	SupplierID            uuid.UUID       `json:"supplier_id"`
	SupplierName          string          `json:"supplier_name"`
	SupplierInvoiceNumber string          `json:"supplier_invoice_number"`
	OrderID               *uuid.UUID      `json:"order_id"`
	WarehouseID           *uuid.UUID      `json:"warehouse_id"`
	PricesIncludeTax      *bool           `json:"prices_include_tax"`
	TransactionType       string          `json:"transaction_type"`
	TransactionCode       string          `json:"transaction_code"`
	TaxInvoiceNumber      string          `json:"tax_invoice_number"`
	TaxInvoiceDate        datex.Date      `json:"tax_invoice_date"`
	PPNCreditable         *bool           `json:"ppn_creditable"`
	Discount              tax.Discount    `json:"discount"`
	Subtotal              money.D         `json:"subtotal"`
	DiscountTotal         money.D         `json:"discount_total"`
	DPP                   money.D         `json:"dpp"`
	OtherDPP              money.D         `json:"other_dpp"`
	PPN                   money.D         `json:"ppn"`
	PPnBM                 money.D         `json:"ppnbm"`
	Total                 money.D         `json:"total"`
	Withholding           money.D         `json:"withholding"`
	AmountDue             money.D         `json:"amount_due"`
	Paid                  money.D         `json:"paid"`
	Credited              money.D         `json:"credited"`
	Balance               money.D         `json:"balance"`
	Status                string          `json:"status"`
	Memo                  string          `json:"memo"`
	Lines                 []BillLine      `json:"lines"`
	Taxes                 []tax.TaxAmount `json:"taxes"`
	// Withholdings: on input, only tax_id, slip_number and slip_date are read.
	Withholdings []Withholding `json:"withholdings"`
	// Settlements are the payments, down payments and returns on the bill
	// (response only).
	Settlements []Settlement `json:"settlements"`
}

type receiptLineRef struct {
	ID, ReceiptID, SupplierID, ItemID uuid.UUID
	OrderLineID                       *uuid.UUID
	UnitID                            *uuid.UUID
	Status, Description               string
	Qty, BaseQty, UnitCost, Total     money.D
}

func getReceiptLine(ctx context.Context, q dbx.Querier, id uuid.UUID) (receiptLineRef, error) {
	var r receiptLineRef
	err := q.QueryRow(ctx, `
		SELECT rl.id, rl.receipt_id, g.supplier_id, rl.item_id, rl.order_line_id, rl.unit_id, g.status, rl.description, rl.qty, rl.base_qty, rl.unit_cost, rl.total
		FROM goods_receipt_lines rl JOIN goods_receipts g ON g.id = rl.receipt_id WHERE rl.business_id = $1 AND rl.id = $2`, tenancy.From(ctx).ID, id).
		Scan(&r.ID, &r.ReceiptID, &r.SupplierID, &r.ItemID, &r.OrderLineID, &r.UnitID, &r.Status, &r.Description, &r.Qty, &r.BaseQty, &r.UnitCost, &r.Total)
	return r, err
}

// billedOnReceiptLine is the base quantity and GRNI value billed against a
// receipt line by live bills.
func billedOnReceiptLine(ctx context.Context, q dbx.Querier, id, exceptBill uuid.UUID) (qty, value money.D, err error) {
	err = q.QueryRow(ctx, `
		SELECT COALESCE(sum(bl.base_qty), 0), COALESCE(sum(bl.grni_amount), 0) FROM purchase_bill_lines bl JOIN purchase_bills b ON b.id = bl.bill_id
		WHERE bl.receipt_line_id = $1 AND b.status <> 'void' AND b.id <> $2`, id, exceptBill).Scan(&qty, &value)
	return
}

func billDefaults(b *Bill, sup supplierDefaults) error {
	if b.PricesIncludeTax == nil {
		v := sup.pricesIncl
		b.PricesIncludeTax = &v
	}
	if b.TransactionType == "" {
		b.TransactionType = sup.txType
	}
	if b.TransactionType == "" {
		b.TransactionType = "CTAS_INVOICE"
	}
	if !tax.ValidPurchaseType(b.TransactionType) {
		return httpjson.Invalid(map[string]string{"transaction_type": "invalid"})
	}
	if b.TransactionCode == "" {
		b.TransactionCode = sup.txCode
	}
	if b.DueDate.IsZero() {
		b.DueDate = datex.Of(b.Date.AddDate(0, 0, int(sup.termsDays)))
	}
	if b.DueDate.Before(b.Date.Time) {
		return httpjson.Invalid(map[string]string{"due_date": "before_date"})
	}
	// Aggregated (digunggung) invoices and non-creditable supplies never
	// give creditable input tax.
	if b.TransactionType == "NON_CREDITABLE" || b.TransactionType == "DIGUNGGUNG" {
		f := false
		b.PPNCreditable = &f
	}
	if b.PPNCreditable == nil {
		t := true
		b.PPNCreditable = &t
	}
	return nil
}

type supplierDefaults struct {
	pricesIncl     bool
	txType, txCode string
	termsDays      int32
}

// SaveBill creates (bill.ID == Nil) or replaces a bill: it calculates the
// taxes, moves stock for stocked items billed without a receipt, registers
// fixed assets for asset lines, posts (or reposts) the journal entry and
// records the PPh withheld. A bill with returns can't be edited; a bill
// with payments can, as long as the new amount still covers them.
func SaveBill(ctx context.Context, q dbx.Querier, bill *Bill) error {
	b := tenancy.From(ctx)
	f := map[string]string{}
	if bill.Date.IsZero() {
		f["date"] = "required"
	}
	if len(bill.Lines) == 0 {
		f["lines"] = "required"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, bill.Date.Time); err != nil {
		return err
	}
	sup, err := supplier(ctx, q, bill.SupplierID)
	if err != nil {
		return err
	}
	bill.SupplierName = sup.Name
	bill.SupplierInvoiceNumber = strings.TrimSpace(bill.SupplierInvoiceNumber)
	if sup.RequiresInvoiceNumber && bill.SupplierInvoiceNumber == "" {
		return httpjson.Invalid(map[string]string{"supplier_invoice_number": "supplier_invoice_required"})
	}
	if err := billDefaults(bill, supplierDefaults{sup.PricesIncludeTax, sup.PurchaseTransactionType, sup.PurchaseTransactionCode, sup.PaymentTermsDays}); err != nil {
		return err
	}
	if bill.OrderID != nil {
		var osup uuid.UUID
		if err := q.QueryRow(ctx, `SELECT supplier_id FROM purchase_orders WHERE business_id = $1 AND id = $2 AND status <> 'void'`, b.ID, *bill.OrderID).Scan(&osup); err != nil {
			return errNotOpen("order_id")
		}
		if osup != bill.SupplierID {
			return httpjson.Invalid(map[string]string{"order_id": "other_supplier"})
		}
	}

	action := "create"
	var touchedReceiptLines []uuid.UUID
	touchedOrders := map[uuid.UUID]bool{}
	slips := map[uuid.UUID]Withholding{}
	for _, w := range bill.Withholdings {
		slips[w.TaxID] = w
	}
	if bill.ID == uuid.Nil {
		if bill.Number, err = numbering.Next(ctx, q, b.ID, SourceBill, bill.Date.Time); err != nil {
			return err
		}
		if err := q.QueryRow(ctx, `INSERT INTO purchase_bills (business_id, number, date, due_date, supplier_id) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			b.ID, bill.Number, bill.Date.Time, bill.DueDate.Time, bill.SupplierID).Scan(&bill.ID); err != nil {
			return err
		}
	} else {
		action = "update"
		var status string
		var oldDate time.Time
		var oldOrder *uuid.UUID
		if err := q.QueryRow(ctx, `SELECT number, status, date, order_id FROM purchase_bills WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, bill.ID).
			Scan(&bill.Number, &status, &oldDate, &oldOrder); err != nil {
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
		if oldOrder != nil {
			touchedOrders[*oldOrder] = true
		}
		var hasReturns bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM purchase_returns WHERE bill_id = $1)`, bill.ID).Scan(&hasReturns); err != nil {
			return err
		}
		if hasReturns {
			return httpjson.Conflict("bill_has_returns", "this bill has returns and can't be edited")
		}
		old, err := undoBillLines(ctx, q, bill.ID)
		if err != nil {
			return err
		}
		touchedReceiptLines = append(touchedReceiptLines, old.receiptLines...)
		for _, o := range old.orders {
			touchedOrders[o] = true
		}
		// Keep slip numbers entered earlier unless the request gives new ones.
		rows, err := q.Query(ctx, `SELECT tax_id, slip_number, slip_date FROM purchase_withholdings WHERE bill_id = $1 AND payment_id IS NULL`, bill.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var w Withholding
			var d *time.Time
			if err := rows.Scan(&w.TaxID, &w.SlipNumber, &d); err != nil {
				rows.Close()
				return err
			}
			if d != nil {
				w.SlipDate = datex.Of(*d)
			}
			if _, ok := slips[w.TaxID]; !ok {
				slips[w.TaxID] = w
			}
		}
		rows.Close()
		for _, s := range []string{`DELETE FROM purchase_bill_lines WHERE bill_id = $1`, `DELETE FROM purchase_bill_taxes WHERE bill_id = $1`,
			`DELETE FROM purchase_withholdings WHERE bill_id = $1 AND payment_id IS NULL`} {
			if _, err := q.Exec(ctx, s, bill.ID); err != nil {
				return err
			}
		}
	}
	if bill.OrderID != nil {
		touchedOrders[*bill.OrderID] = true
	}

	// Resolve lines.
	type prepared struct {
		item    *itemRow
		receipt *receiptLineRef
	}
	prep := make([]prepared, len(bill.Lines))
	tl := make([]taxLine, len(bill.Lines))
	for i := range bill.Lines {
		l := &bill.Lines[i]
		p := &prep[i]
		if l.LineType == "" {
			switch {
			case l.AssetCategoryID != nil:
				l.LineType = LineAsset
			case l.ItemID != nil || l.ReceiptLineID != nil || l.OrderLineID != nil:
				l.LineType = LineItem
			default:
				l.LineType = LineAccount
			}
		}
		var defPrice money.D
		var defDisc tax.Discount
		var defTaxes []uuid.UUID
		haveDefaults := false
		if l.ReceiptLineID != nil {
			rl, err := getReceiptLine(ctx, q, *l.ReceiptLineID)
			if err != nil {
				return httpjson.Invalid(map[string]string{lineField(i, "receipt_line_id"): "not_found"})
			}
			if rl.SupplierID != bill.SupplierID {
				return httpjson.Invalid(map[string]string{lineField(i, "receipt_line_id"): "other_supplier"})
			}
			if rl.Status == "void" {
				return httpjson.Invalid(map[string]string{lineField(i, "receipt_line_id"): "receipt_void"})
			}
			p.receipt = &rl
			l.LineType = LineItem
			l.ItemID = &rl.ItemID
			l.UnitID = rl.UnitID
			l.OrderLineID = rl.OrderLineID
			if l.Description == "" {
				l.Description = rl.Description
			}
			if l.Qty.IsZero() {
				billed, _, err := billedOnReceiptLine(ctx, q, rl.ID, bill.ID)
				if err != nil {
					return err
				}
				l.Qty = rl.BaseQty.Sub(billed).Mul(rl.Qty).DivRound(rl.BaseQty, 4)
			}
			defPrice, haveDefaults = rl.UnitCost, true
			touchedReceiptLines = append(touchedReceiptLines, rl.ID)
		}
		if l.OrderLineID != nil {
			ol, err := getOrderLine(ctx, q, *l.OrderLineID)
			if err != nil {
				return httpjson.Invalid(map[string]string{lineField(i, "order_line_id"): "not_found"})
			}
			if ol.SupplierID != bill.SupplierID || ol.Status == "void" {
				return httpjson.Invalid(map[string]string{lineField(i, "order_line_id"): "other_supplier"})
			}
			touchedOrders[ol.OrderID] = true
			if bill.OrderID == nil {
				bill.OrderID = &ol.OrderID
			}
			if p.receipt == nil {
				l.ItemID, l.UnitID = ol.ItemID, ol.UnitID
				if l.AccountID == nil {
					l.AccountID = ol.AccountID
				}
				if ol.ItemID == nil {
					l.LineType = LineAccount
				}
				if l.Qty.IsZero() {
					l.Qty = ol.Qty.Sub(ol.QtyBilled)
				}
			}
			if l.Description == "" {
				l.Description = ol.Description
			}
			defPrice, defDisc, defTaxes, haveDefaults = ol.UnitPrice, ol.Discount, ol.TaxIDs, true
		}
		if haveDefaults && l.UnitPrice.IsZero() {
			l.UnitPrice = defPrice
			if l.Discount.IsZero() {
				l.Discount = defDisc
			}
		}
		if l.TaxIDs == nil && l.TaxGroupID == nil && defTaxes != nil {
			l.TaxIDs = defTaxes
		}
		if !l.Qty.IsPositive() {
			return httpjson.Invalid(map[string]string{lineField(i, "qty"): "must_be_positive"})
		}
		l.BaseQty = l.Qty
		switch l.LineType {
		case LineItem:
			if l.ItemID == nil {
				return httpjson.Invalid(map[string]string{lineField(i, "item_id"): "required"})
			}
			it, err := items.Get(ctx, q, *l.ItemID)
			if err != nil {
				return httpjson.Invalid(map[string]string{lineField(i, "item_id"): "not_found"})
			}
			p.item = &it
			if l.Description == "" {
				l.Description = it.Name
			}
			if l.TaxIDs == nil && l.TaxGroupID == nil && it.PurchaseTaxID != nil {
				l.TaxIDs = []uuid.UUID{*it.PurchaseTaxID}
			}
			if l.UnitPrice.IsZero() && !haveDefaults {
				l.UnitPrice = it.BuyPrice
			}
			if l.BaseQty, err = items.ToBaseQty(ctx, q, it, l.UnitID, l.Qty); err != nil {
				return httpjson.Invalid(map[string]string{lineField(i, "unit_id"): "unit_not_on_item"})
			}
			if l.AccountID != nil && !items.IsStocked(it) {
				if _, err := postableAccount(ctx, q, *l.AccountID, lineField(i, "account_id")); err != nil {
					return err
				}
			}
			if items.IsStocked(it) {
				l.AccountID = nil
			}
		case LineAccount:
			if l.AccountID == nil {
				return httpjson.Invalid(map[string]string{lineField(i, "account_id"): "required"})
			}
			if _, err := postableAccount(ctx, q, *l.AccountID, lineField(i, "account_id")); err != nil {
				return err
			}
			l.ItemID = nil
		case LineAsset:
			if l.AssetCategoryID == nil {
				return httpjson.Invalid(map[string]string{lineField(i, "asset_category_id"): "required"})
			}
			if l.AssetName == "" {
				l.AssetName = l.Description
			}
			if l.AssetName == "" {
				return httpjson.Invalid(map[string]string{lineField(i, "asset_name"): "required"})
			}
			l.ItemID, l.ReceiptLineID, l.AccountID = nil, nil, nil
		default:
			return httpjson.Invalid(map[string]string{lineField(i, "line_type"): "invalid"})
		}
		tl[i] = taxLine{Qty: l.Qty, UnitPrice: l.UnitPrice, Discount: l.Discount, TaxIDs: &l.TaxIDs, TaxGroupID: l.TaxGroupID}
	}

	res, taxRows, err := calculate(ctx, q, bill.Date.Time, *bill.PricesIncludeTax, bill.TransactionCode, bill.Discount, tl)
	if err != nil {
		return err
	}
	bill.Subtotal, bill.DiscountTotal, bill.DPP, bill.OtherDPP = res.Subtotal, res.Discount, res.DPP, res.OtherDPP
	bill.PPN, bill.PPnBM, bill.Total, bill.Withholding, bill.AmountDue = res.PPN, res.PPnBM, res.Total, res.Withholding, res.AmountDue
	if !res.PPN.IsZero() || !res.PPnBM.IsZero() {
		if err := vat.CheckOpen(ctx, q, bill.Date.Time); err != nil {
			return err
		}
	}
	bill.Taxes = res.Taxes

	if _, err := q.Exec(ctx, `
		UPDATE purchase_bills SET date=$3, due_date=$4, supplier_id=$5, supplier_invoice_number=$6, order_id=$7, warehouse_id=$8,
			prices_include_tax=$9, transaction_type=$10, transaction_code=$11, tax_invoice_number=$12, tax_invoice_date=$13, ppn_creditable=$14,
			discount_percent=$15, discount_amount=$16, subtotal=$17, discount=$18, dpp=$19, other_dpp=$20, ppn=$21, ppnbm=$22, total=$23,
			withholding=$24, amount_due=$25, memo=$26, status='open', updated_at=now()
		WHERE business_id=$1 AND id=$2`,
		b.ID, bill.ID, bill.Date.Time, bill.DueDate.Time, bill.SupplierID, bill.SupplierInvoiceNumber, bill.OrderID, bill.WarehouseID,
		*bill.PricesIncludeTax, bill.TransactionType, bill.TransactionCode, bill.TaxInvoiceNumber, bill.TaxInvoiceDate.Ptr(), *bill.PPNCreditable,
		bill.Discount.Percent, bill.Discount.Amount, bill.Subtotal, bill.DiscountTotal, bill.DPP, bill.OtherDPP, bill.PPN, bill.PPnBM, bill.Total,
		bill.Withholding, bill.AmountDue, bill.Memo); err != nil {
		if dbx.IsForeignKeyViolation(err) {
			return errNotOpen("warehouse_id")
		}
		return err
	}

	desc := "Tagihan pembelian " + bill.Number + " - " + sup.Name
	var lines []ledger.Line
	creditable := *bill.PPNCreditable && !res.PPNNotCollected
	var grniAcct uuid.UUID
	warehouse := bill.WarehouseID
	localBilled := map[uuid.UUID]struct{ qty, value money.D }{}
	for i := range bill.Lines {
		l := &bill.Lines[i]
		p := prep[i]
		lr := res.Lines[i]
		l.DPP, l.PPN, l.PPnBM, l.Total = lr.DPP, lr.PPN, lr.PPnBM, lr.Total
		creditPPN := money.Zero
		if creditable && lr.PPN.IsPositive() {
			creditPPN = lr.PPN
			t, ok := ppnTax(l.TaxIDs, taxRows)
			if ok {
				acct, err := tax.PurchaseAccount(ctx, q, t)
				if err != nil {
					return err
				}
				lines = append(lines, ledger.Dr(acct, creditPPN, desc))
			}
		}
		l.Cost = lr.Total.Sub(creditPPN)
		l.GRNIAmount = money.Zero
		l.QtyReturned = money.Zero
		if err := q.QueryRow(ctx, `
			INSERT INTO purchase_bill_lines (bill_id, business_id, line_no, line_type, item_id, account_id, asset_category_id, asset_name,
				order_line_id, receipt_line_id, description, qty, unit_id, base_qty, unit_price, discount_percent, discount_amount, tax_ids,
				dpp, ppn, ppnbm, total, cost)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23) RETURNING id`,
			bill.ID, b.ID, i+1, l.LineType, l.ItemID, l.AccountID, l.AssetCategoryID, l.AssetName, l.OrderLineID, l.ReceiptLineID,
			l.Description, l.Qty, l.UnitID, l.BaseQty, l.UnitPrice, l.Discount.Percent, l.Discount.Amount, l.TaxIDs,
			l.DPP, l.PPN, l.PPnBM, l.Total, l.Cost).Scan(&l.ID); err != nil {
			if dbx.IsForeignKeyViolation(err) {
				return httpjson.Invalid(map[string]string{lineField(i, "asset_category_id"): "not_found"})
			}
			return err
		}
		var debit uuid.UUID
		switch {
		case l.LineType == LineAsset:
			name, qty, cost, date := l.AssetName, l.Qty, l.Cost, datex.Of(bill.Date.Time)
			mode, descr := "paid_elsewhere", "Dari tagihan "+bill.Number
			a, err := assets.CreateAsset(ctx, q, assets.AssetInput{Name: &name, CategoryID: l.AssetCategoryID, AcquisitionDate: &date,
				Cost: &cost, Quantity: &qty, ContactID: &bill.SupplierID, Description: &descr, AcquisitionMode: &mode})
			if err != nil {
				if he, ok := err.(*httpjson.Error); ok && he.Fields != nil {
					fields := map[string]string{}
					for k, v := range he.Fields {
						fields[lineField(i, "asset_"+k)] = v
					}
					return httpjson.Invalid(fields)
				}
				return err
			}
			l.AssetID = &a.ID
			debit = a.AssetAccountID
		case l.LineType == LineAccount:
			debit = *l.AccountID
		case items.IsStocked(*p.item) && p.receipt != nil:
			rl := p.receipt
			if grniAcct == uuid.Nil {
				if grniAcct, err = ledger.Mapped(ctx, q, "grni"); err != nil {
					return err
				}
			}
			billedQty, billedValue, err := billedOnReceiptLine(ctx, q, rl.ID, bill.ID)
			if err != nil {
				return err
			}
			lb := localBilled[rl.ID]
			billedQty, billedValue = billedQty.Add(lb.qty), billedValue.Add(lb.value)
			remaining := rl.BaseQty.Sub(billedQty)
			if l.BaseQty.GreaterThan(remaining) {
				return httpjson.Invalid(map[string]string{lineField(i, "qty"): "exceeds_received"})
			}
			if l.BaseQty.Equal(remaining) {
				l.GRNIAmount = rl.Total.Sub(billedValue)
			} else {
				l.GRNIAmount = money.Round2(rl.Total.Mul(l.BaseQty).Div(rl.BaseQty))
			}
			localBilled[rl.ID] = struct{ qty, value money.D }{lb.qty.Add(l.BaseQty), lb.value.Add(l.GRNIAmount)}
			lines = append(lines, ledger.Dr(grniAcct, l.GRNIAmount, desc).WithContact(&bill.SupplierID))
			if variance := l.Cost.Sub(l.GRNIAmount); !variance.IsZero() {
				acct, err := items.COGSAccount(ctx, q, *p.item)
				if err != nil {
					return err
				}
				lines = append(lines, ledger.Dr(acct, variance, desc+" (selisih harga)"))
			}
			if _, err := q.Exec(ctx, `UPDATE purchase_bill_lines SET grni_amount = $2 WHERE id = $1`, l.ID, l.GRNIAmount); err != nil {
				return err
			}
			continue
		case items.IsStocked(*p.item):
			if warehouse == nil {
				wh, err := inventory.DefaultWarehouse(ctx, q)
				if err != nil {
					return err
				}
				warehouse = &wh
			}
			if err := inventory.Receive(ctx, q, inventory.ReceiveInput{ItemID: *l.ItemID, WarehouseID: *warehouse, Date: bill.Date.Time,
				Qty: l.BaseQty, UnitCost: l.Cost.DivRound(l.BaseQty, 4), TotalCost: l.Cost,
				Source: inventory.Source{SourceType: SourceBill, SourceID: bill.ID, SourceLineID: &l.ID, SourceNumber: bill.Number}}); err != nil {
				return err
			}
			if debit, err = items.InventoryAccount(ctx, q, *p.item); err != nil {
				return err
			}
		default: // non-stock item or service
			if l.AccountID != nil {
				debit = *l.AccountID
			} else if debit, err = items.ExpenseAccount(ctx, q, *p.item); err != nil {
				return err
			}
		}
		l.AccountID = &debit
		if _, err := q.Exec(ctx, `UPDATE purchase_bill_lines SET account_id = $2, asset_id = $3 WHERE id = $1`, l.ID, debit, l.AssetID); err != nil {
			return err
		}
		lines = append(lines, ledger.Dr(debit, l.Cost, desc))
	}
	ap, err := apAccount(ctx, q, sup)
	if err != nil {
		return err
	}
	lines = append(lines, ledger.Cr(ap, res.AmountDue, desc).WithContact(&bill.SupplierID))

	// Taxes and withholding.
	if err := checkPaymentWithholdings(ctx, q, bill.ID, res); err != nil {
		return err
	}
	bill.Withholdings = []Withholding{}
	for _, t := range res.Taxes {
		if _, err := q.Exec(ctx, `INSERT INTO purchase_bill_taxes (bill_id, business_id, tax_id, code, kind, rate, is_withholding, base, other_base, amount)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, bill.ID, b.ID, t.TaxID, t.Code, t.Kind, t.Rate, t.IsWithholding, t.Base, t.OtherBase, t.Amount); err != nil {
			return err
		}
		if !t.IsWithholding || !t.Amount.IsPositive() {
			continue
		}
		row := taxRows[t.TaxID]
		acct, err := tax.PurchaseAccount(ctx, q, row)
		if err != nil {
			return err
		}
		lines = append(lines, ledger.Cr(acct, t.Amount, desc+" ("+t.Code+")").WithContact(&bill.SupplierID))
		w := Withholding{BillID: bill.ID, TaxID: t.TaxID, Kind: t.Kind, ObjectCode: row.PphObjectCode, ObjectName: row.PphObjectName,
			Rate: t.Rate, Base: t.Base, Amount: t.Amount}
		if s, ok := slips[t.TaxID]; ok {
			w.SlipNumber, w.SlipDate = s.SlipNumber, s.SlipDate
		}
		if err := q.QueryRow(ctx, `
			INSERT INTO purchase_withholdings (business_id, bill_id, supplier_id, date, tax_id, kind, object_code, object_name, rate, base, amount, slip_number, slip_date)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`,
			b.ID, bill.ID, bill.SupplierID, bill.Date.Time, t.TaxID, t.Kind, w.ObjectCode, w.ObjectName, w.Rate, w.Base, w.Amount, w.SlipNumber, w.SlipDate.Ptr()).Scan(&w.ID); err != nil {
			return err
		}
		bill.Withholdings = append(bill.Withholdings, w)
	}
	if _, err := ledger.Repost(ctx, q, ledger.Entry{Date: bill.Date.Time, SourceType: SourceBill, SourceID: &bill.ID, SourceNumber: bill.Number,
		Memo: desc, Lines: lines}); err != nil {
		return err
	}
	if err := refreshReceipts(ctx, q, touchedReceiptLines); err != nil {
		return err
	}
	for id := range touchedOrders {
		if err := refreshOrder(ctx, q, &id); err != nil {
			return err
		}
	}
	if err := refreshBill(ctx, q, bill.ID); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: SourceBill, EntityID: bill.ID, Summary: bill.Number + " Rp" + bill.Total.StringFixed(0)})
}

type itemRow = sqlc.Item

type undone struct {
	receiptLines []uuid.UUID
	orders       []uuid.UUID
}

// undoBillLines removes the side effects of a bill's lines (stock received
// at bill time, fixed assets) and returns the receipt lines and orders it
// touched. The caller reverses the ledger entry.
func undoBillLines(ctx context.Context, q dbx.Querier, billID uuid.UUID) (undone, error) {
	var u undone
	rows, err := q.Query(ctx, `
		SELECT bl.receipt_line_id, ol.order_id, bl.asset_id FROM purchase_bill_lines bl
		LEFT JOIN purchase_order_lines ol ON ol.id = bl.order_line_id WHERE bl.bill_id = $1`, billID)
	if err != nil {
		return u, err
	}
	var assetIDs []uuid.UUID
	for rows.Next() {
		var rl, o, a *uuid.UUID
		if err := rows.Scan(&rl, &o, &a); err != nil {
			rows.Close()
			return u, err
		}
		if rl != nil {
			u.receiptLines = append(u.receiptLines, *rl)
		}
		if o != nil {
			u.orders = append(u.orders, *o)
		}
		if a != nil {
			assetIDs = append(assetIDs, *a)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return u, err
	}
	for _, id := range assetIDs {
		if err := assets.DeleteAsset(ctx, q, id); err != nil && err != httpjson.ErrNotFound {
			if he, ok := err.(*httpjson.Error); ok && he.Code == "depreciation_posted" {
				return u, httpjson.Conflict("asset_depreciated", "an asset from this bill has posted depreciation; reset it before changing the bill")
			}
			return u, err
		}
	}
	return u, inventory.ReverseSource(ctx, q, SourceBill, billID)
}

// refreshBill recomputes what has been paid and credited on a bill, its
// balance and status. It refuses a negative balance.
func refreshBill(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	var balance money.D
	err := q.QueryRow(ctx, `
		WITH s AS (
			SELECT COALESCE((SELECT sum(a.amount + a.discount + a.withheld) FROM purchase_payment_allocations a JOIN purchase_payments p ON p.id = a.payment_id
				WHERE a.bill_id = $1 AND p.status <> 'void'), 0)
			     + COALESCE((SELECT sum(amount) FROM purchase_deposit_applications WHERE bill_id = $1), 0) AS paid,
			       COALESCE((SELECT sum(applied_to_bill) FROM purchase_returns WHERE bill_id = $1 AND status <> 'void'), 0) AS credited)
		UPDATE purchase_bills b SET paid = s.paid, credited = s.credited, balance = b.amount_due - s.paid - s.credited,
			status = CASE WHEN b.status = 'void' THEN 'void'
				WHEN b.amount_due - s.paid - s.credited <= 0 THEN 'paid'
				WHEN s.paid + s.credited > 0 THEN 'partial' ELSE 'open' END
		FROM s WHERE b.id = $1 RETURNING b.balance`, id).Scan(&balance)
	if err != nil {
		return err
	}
	if balance.IsNegative() {
		return httpjson.Conflict("bill_overpaid", "the amount paid or credited on this bill would exceed what is owed")
	}
	return nil
}

// VoidBill reverses a bill that has no payments, down payments or returns.
func VoidBill(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	var number, status string
	var date time.Time
	var paid, credited money.D
	var orderID *uuid.UUID
	if err := q.QueryRow(ctx, `SELECT number, status, date, paid, credited, order_id FROM purchase_bills WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, id).
		Scan(&number, &status, &date, &paid, &credited, &orderID); err != nil {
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
	if !paid.IsZero() || !credited.IsZero() {
		return httpjson.Conflict("bill_has_payments", "void the payments, down payment applications and returns of this bill first")
	}
	u, err := undoBillLines(ctx, q, id)
	if err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceBill, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `DELETE FROM purchase_withholdings WHERE bill_id = $1`, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE purchase_bills SET status = 'void', balance = 0, updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE purchase_bill_lines SET asset_id = NULL WHERE bill_id = $1`, id); err != nil {
		return err
	}
	if err := refreshReceipts(ctx, q, u.receiptLines); err != nil {
		return err
	}
	if orderID != nil {
		u.orders = append(u.orders, *orderID)
	}
	for _, o := range u.orders {
		if err := refreshOrder(ctx, q, &o); err != nil {
			return err
		}
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: SourceBill, EntityID: id, Summary: number})
}

// GetBill loads a bill with its lines, taxes and withholding.
func GetBill(ctx context.Context, q dbx.Querier, id uuid.UUID) (Bill, error) {
	bill := Bill{ID: id, Lines: []BillLine{}, Taxes: []tax.TaxAmount{}, Withholdings: []Withholding{}}
	var incl, cred bool
	var taxDate *time.Time
	err := q.QueryRow(ctx, `
		SELECT b.number, b.date, b.due_date, b.supplier_id, c.name, b.supplier_invoice_number, b.order_id, b.warehouse_id, b.prices_include_tax,
			b.transaction_type, b.transaction_code, b.tax_invoice_number, b.tax_invoice_date, b.ppn_creditable, b.discount_percent, b.discount_amount,
			b.subtotal, b.discount, b.dpp, b.other_dpp, b.ppn, b.ppnbm, b.total, b.withholding, b.amount_due, b.paid, b.credited, b.balance, b.status, b.memo
		FROM purchase_bills b JOIN contacts c ON c.id = b.supplier_id WHERE b.business_id = $1 AND b.id = $2`, tenancy.From(ctx).ID, id).
		Scan(&bill.Number, &bill.Date.Time, &bill.DueDate.Time, &bill.SupplierID, &bill.SupplierName, &bill.SupplierInvoiceNumber, &bill.OrderID,
			&bill.WarehouseID, &incl, &bill.TransactionType, &bill.TransactionCode, &bill.TaxInvoiceNumber, &taxDate, &cred,
			&bill.Discount.Percent, &bill.Discount.Amount, &bill.Subtotal, &bill.DiscountTotal, &bill.DPP, &bill.OtherDPP, &bill.PPN, &bill.PPnBM,
			&bill.Total, &bill.Withholding, &bill.AmountDue, &bill.Paid, &bill.Credited, &bill.Balance, &bill.Status, &bill.Memo)
	if dbx.IsNoRows(err) {
		return bill, httpjson.ErrNotFound
	}
	if err != nil {
		return bill, err
	}
	bill.PricesIncludeTax, bill.PPNCreditable = &incl, &cred
	if taxDate != nil {
		bill.TaxInvoiceDate = datex.Of(*taxDate)
	}
	rows, err := q.Query(ctx, `
		SELECT id, line_type, item_id, account_id, asset_category_id, asset_name, asset_id, order_line_id, receipt_line_id, description, qty, unit_id,
			base_qty, unit_price, discount_percent, discount_amount, tax_ids, dpp, ppn, ppnbm, total, cost, grni_amount, qty_returned
		FROM purchase_bill_lines WHERE bill_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return bill, err
	}
	for rows.Next() {
		var l BillLine
		if err := rows.Scan(&l.ID, &l.LineType, &l.ItemID, &l.AccountID, &l.AssetCategoryID, &l.AssetName, &l.AssetID, &l.OrderLineID, &l.ReceiptLineID,
			&l.Description, &l.Qty, &l.UnitID, &l.BaseQty, &l.UnitPrice, &l.Discount.Percent, &l.Discount.Amount, &l.TaxIDs, &l.DPP, &l.PPN, &l.PPnBM,
			&l.Total, &l.Cost, &l.GRNIAmount, &l.QtyReturned); err != nil {
			rows.Close()
			return bill, err
		}
		bill.Lines = append(bill.Lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return bill, err
	}
	rows, err = q.Query(ctx, `SELECT tax_id, code, kind, rate, is_withholding, base, other_base, amount FROM purchase_bill_taxes WHERE bill_id = $1 ORDER BY is_withholding, code`, id)
	if err != nil {
		return bill, err
	}
	for rows.Next() {
		var t tax.TaxAmount
		if err := rows.Scan(&t.TaxID, &t.Code, &t.Kind, &t.Rate, &t.IsWithholding, &t.Base, &t.OtherBase, &t.Amount); err != nil {
			rows.Close()
			return bill, err
		}
		bill.Taxes = append(bill.Taxes, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return bill, err
	}
	ws, err := listWithholdings(ctx, q, `w.bill_id = $2 AND w.payment_id IS NULL`, id)
	if err != nil {
		return bill, err
	}
	for _, w := range ws {
		bill.Withholdings = append(bill.Withholdings, w.Withholding)
	}
	if bill.Settlements, err = BillSettlements(ctx, q, id); err != nil {
		return bill, err
	}
	return bill, nil
}

// WithholdingRow is a withholding with its bill and supplier.
type WithholdingRow struct {
	Withholding
	Date         datex.Date `json:"date"`
	BillNumber   string     `json:"bill_number"`
	SupplierID   uuid.UUID  `json:"supplier_id"`
	SupplierName string     `json:"supplier_name"`
	SupplierNPWP string     `json:"supplier_npwp"`
}

func listWithholdings(ctx context.Context, q dbx.Querier, where string, args ...any) ([]WithholdingRow, error) {
	rows, err := q.Query(ctx, `
		SELECT w.id, w.bill_id, w.payment_id, w.tax_id, w.kind, w.object_code, w.object_name, w.rate, w.base, w.amount, w.slip_number, w.slip_date,
			w.date, b.number, w.supplier_id, c.name, c.tax_id_number
		FROM purchase_withholdings w JOIN purchase_bills b ON b.id = w.bill_id JOIN contacts c ON c.id = w.supplier_id
		WHERE w.business_id = $1 AND b.status <> 'void' AND `+where+` ORDER BY w.date, b.number, w.kind`, append([]any{tenancy.From(ctx).ID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WithholdingRow{}
	for rows.Next() {
		var w WithholdingRow
		var slip *time.Time
		if err := rows.Scan(&w.ID, &w.BillID, &w.PaymentID, &w.TaxID, &w.Kind, &w.ObjectCode, &w.ObjectName, &w.Rate, &w.Base, &w.Amount, &w.SlipNumber, &slip,
			&w.Date.Time, &w.BillNumber, &w.SupplierID, &w.SupplierName, &w.SupplierNPWP); err != nil {
			return nil, err
		}
		if slip != nil {
			w.SlipDate = datex.Of(*slip)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// SetWithholdingSlip records our withholding slip number and date.
func SetWithholdingSlip(ctx context.Context, q dbx.Querier, id uuid.UUID, number string, date datex.Date) error {
	tag, err := q.Exec(ctx, `UPDATE purchase_withholdings SET slip_number = $3, slip_date = $4, updated_at = now() WHERE business_id = $1 AND id = $2`,
		tenancy.From(ctx).ID, id, number, date.Ptr())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpjson.ErrNotFound
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "purchase_withholding", EntityID: id, Summary: "Bukti potong " + number})
}
