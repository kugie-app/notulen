package imports

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/purchases"
	"github.com/kugie-app/notulen/apps/api/internal/sales"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
)

func init() {
	register(EntSalesInvoice, importSalesInvoice)
	register(EntPurchaseBill, importPurchaseBill)
	register(EntSalesPayment, importSalesPayment)
	register(EntPurchasePayment, importPurchasePayment)
	register(EntJournal, importJournal)
}

// docHeader reads what invoices and bills share and checks the date range.
type docHeader struct {
	contact  uuid.UUID
	date     time.Time
	due      time.Time
	taxable  bool
	hasTax   bool // the file says whether the document is taxable
	inclTax  *bool
	discount tax.Discount
}

func (x *executor) docHeader(r *Record, c *rc, contactLabel string) (docHeader, error) {
	var h docHeader
	ref := c.required("contact", contactLabel)
	if c.str("date") == "" {
		c.failf("date", "required", "Date is required")
	}
	h.date = c.date("date")
	h.due = c.date("due_date")
	if c.str("taxable") != "" {
		h.taxable, h.hasTax = c.flag("taxable"), true
	}
	if c.str("prices_include_tax") != "" {
		v := c.flag("prices_include_tax")
		h.inclTax = &v
	}
	h.discount = tax.Discount{Percent: c.num("discount_percent"), Amount: c.num("discount_amount")}
	if len(c.errs) > 0 {
		return h, nil
	}
	if !x.inRange(h.date) {
		return h, skip{"outside the import's date range"}
	}
	if st := strings.ToLower(c.str("status")); st == "void" || st == "batal" || st == "dibatalkan" {
		return h, skip{"void in the source file"}
	}
	id, ok := x.contact(ref)
	if !ok {
		c.failf("contact", "contact_not_found", contactLabel+" "+ref+" not found")
	}
	h.contact = id
	return h, nil
}

// lineTaxes picks the VAT of a line: the document's taxable flag, or the
// line's tax percent.
func (x *executor) lineTaxes(c *rc, h docHeader, p Part) []uuid.UUID {
	ids := []uuid.UUID{}
	taxed := h.taxable
	if !h.hasTax {
		pct := c.numIn(p.F, p.Row, "tax_percent")
		taxed = pct.IsPositive()
	}
	if !taxed {
		return ids
	}
	id, ok := x.ppnFor(h.date)
	if !ok {
		c.fail(p.F, p.Row, "tax_percent", "tax_not_found", "the VAT rate for this date is not set up")
		return ids
	}
	return append(ids, id)
}

type docLine struct {
	row       int
	item      *uuid.UUID
	account   *uuid.UUID
	unit      *uuid.UUID
	warehouse *uuid.UUID
	desc      string
	qty       money.D
	price     money.D
	discount  tax.Discount
	taxes     []uuid.UUID
}

// docLines reads item lines and expense lines.
func (x *executor) docLines(r *Record, c *rc, h docHeader) []docLine {
	var out []docLine
	for _, p := range r.Lines {
		l := docLine{row: p.Row, desc: p.F["description"].V}
		l.qty = c.numIn(p.F, p.Row, "qty")
		if p.F["qty"].V == "" {
			l.qty = decimal.NewFromInt(1)
		}
		l.price = c.numIn(p.F, p.Row, "unit_price")
		l.discount = tax.Discount{Percent: c.numIn(p.F, p.Row, "discount_percent"), Amount: c.numIn(p.F, p.Row, "discount_amount")}
		if v := p.F["item"].V; v != "" {
			if id, ok := x.item(v); ok {
				l.item = &id
			} else if p.F["account"].V == "" {
				c.fail(p.F, p.Row, "item", "item_not_found", "item "+v+" not found")
				continue
			} else if l.desc == "" {
				l.desc = v
			}
		}
		if v := p.F["account"].V; v != "" && l.item == nil {
			if id, ok := x.account(v); ok {
				l.account = &id
				if l.desc == "" {
					l.desc = v
				}
			} else {
				c.fail(p.F, p.Row, "account", "account_not_found", "account "+v+" not found")
				continue
			}
		}
		if l.item == nil && l.account == nil {
			c.fail(p.F, p.Row, "item", "required", "a line needs an item or an account")
			continue
		}
		if v := p.F["unit"].V; v != "" && l.item != nil {
			units := map[string]money.D{}
			x.loadUnits(*l.item, units)
			if f, ok := units[strings.ToLower(v)]; ok && !f.Equal(decimal.NewFromInt(1)) {
				if uid, err := x.unit(v); err == nil {
					l.unit = &uid
				}
			}
		}
		if v := p.F["warehouse"].V; v != "" {
			if wh, err := x.warehouse(v); err == nil {
				l.warehouse = &wh
			}
		}
		l.taxes = x.lineTaxes(c, h, p)
		out = append(out, l)
	}
	for _, p := range r.Expenses {
		l := docLine{row: p.Row, desc: p.F["description"].V, qty: decimal.NewFromInt(1), price: c.numIn(p.F, p.Row, "amount"), taxes: []uuid.UUID{}}
		if n := p.F["notes"].V; n != "" {
			l.desc = strings.TrimSpace(l.desc + " " + n)
		}
		v := p.F["account"].V
		if l.desc == "" {
			l.desc = v
		}
		id, ok := x.account(v)
		if !ok {
			c.fail(p.F, p.Row, "account", "account_not_found", "account "+v+" not found")
			continue
		}
		l.account = &id
		out = append(out, l)
	}
	if len(out) == 0 && len(c.errs) == 0 {
		c.failf("number", "no_lines", "the document has no lines")
	}
	return out
}

func importSalesInvoice(x *executor, r *Record, c *rc) (string, error) {
	h, err := x.docHeader(r, c, "Customer")
	if err != nil || len(c.errs) > 0 {
		return "", err
	}
	key := keyOf(r)
	if _, ok := x.done("sales_invoice", key); ok {
		return "skipped", nil
	}
	lines := x.docLines(r, c, h)
	if len(c.errs) > 0 {
		return "", nil
	}
	// The invoice keeps the number it had in the source system, so customers
	// and payments still find it; without one it gets the next Notulen number.
	inv := &sales.Invoice{Doc: sales.Doc{ContactID: h.contact, Date: datex.Of(h.date), Number: c.str("number"), Reference: c.str("reference"),
		Notes: c.str("notes"), PricesIncludeTax: h.inclTax, Discount: h.discount}, FakturNumber: c.str("faktur_number")}
	x.freeInvoiceNumber(r, inv)
	if !h.due.IsZero() {
		inv.DueDate = datex.Of(h.due)
	}
	inv.Draft = strings.EqualFold(c.str("status"), "draft")
	for _, l := range lines {
		c.lineRows = append(c.lineRows, l.row)
		inv.Lines = append(inv.Lines, sales.Line{ItemID: l.item, AccountID: l.account, UnitID: l.unit, WarehouseID: l.warehouse,
			Description: l.desc, Qty: l.qty, UnitPrice: l.price, Discount: l.discount, TaxIDs: l.taxes})
	}
	if err := sales.SaveInvoice(x.ctx, x.q, inv); err != nil {
		return "", err
	}
	return "created", x.record("sales_invoice", key, inv.ID)
}

func importPurchaseBill(x *executor, r *Record, c *rc) (string, error) {
	h, err := x.docHeader(r, c, "Supplier")
	if err != nil || len(c.errs) > 0 {
		return "", err
	}
	key := keyOf(r)
	if _, ok := x.done("purchase_bill", key); ok {
		return "skipped", nil
	}
	tid := c.date("tax_invoice_date")
	lines := x.docLines(r, c, h)
	if len(c.errs) > 0 {
		return "", nil
	}
	bill := &purchases.Bill{SupplierID: h.contact, Date: datex.Of(h.date), SupplierInvoiceNumber: c.str("supplier_invoice_number"),
		PricesIncludeTax: h.inclTax, Discount: h.discount, TaxInvoiceNumber: c.str("tax_invoice_number"), Memo: c.str("notes")}
	if bill.SupplierInvoiceNumber == "" {
		bill.SupplierInvoiceNumber = c.str("number")
	}
	if ref := c.str("reference"); ref != "" && bill.Memo == "" {
		bill.Memo = ref
	}
	if !tid.IsZero() {
		bill.TaxInvoiceDate = datex.Of(tid)
	}
	if !h.due.IsZero() {
		bill.DueDate = datex.Of(h.due)
	} else if d, ok := termsDays(c.str("payment_terms")); ok && d > 0 {
		bill.DueDate = datex.Of(h.date.AddDate(0, 0, int(d)))
	}
	for _, l := range lines {
		c.lineRows = append(c.lineRows, l.row)
		bl := purchases.BillLine{ItemID: l.item, AccountID: l.account, UnitID: l.unit, Description: l.desc, Qty: l.qty,
			UnitPrice: l.price, Discount: l.discount, TaxIDs: l.taxes, LineType: "item"}
		if l.item == nil {
			bl.LineType = "account"
		}
		if l.warehouse != nil && bill.WarehouseID == nil {
			bill.WarehouseID = l.warehouse
		}
		bill.Lines = append(bill.Lines, bl)
	}
	if err := purchases.SaveBill(x.ctx, x.q, bill); err != nil {
		return "", err
	}
	return "created", x.record("purchase_bill", key, bill.ID)
}

// paymentMethod maps a method text to one of allowed.
func paymentMethod(s string, allowed func(string) bool) string {
	n := strings.ToLower(strings.TrimSpace(s))
	var m string
	switch {
	case n == "" || strings.Contains(n, "transfer") || strings.Contains(n, "bank"):
		m = "bank_transfer"
	case strings.Contains(n, "tunai") || strings.Contains(n, "cash") || strings.Contains(n, "kas"):
		m = "cash"
	case strings.Contains(n, "qris"):
		m = "qris"
	case strings.Contains(n, "virtual"):
		m = "virtual_account"
	case strings.Contains(n, "kartu kredit") || strings.Contains(n, "credit card"):
		m = "credit_card"
	default:
		m = "other"
	}
	if !allowed(m) {
		m = "other"
	}
	return m
}

type payHeader struct {
	contact uuid.UUID
	date    time.Time
	account *uuid.UUID
	total   money.D
}

func (x *executor) payHeader(r *Record, c *rc, contactLabel string) (payHeader, error) {
	var h payHeader
	ref := c.required("contact", contactLabel)
	if c.str("date") == "" {
		c.failf("date", "required", "Date is required")
	}
	h.date = c.date("date")
	h.total = c.num("total")
	if len(r.Lines) == 0 {
		c.failf("number", "no_lines", "the payment applies to no invoice")
	}
	if len(c.errs) > 0 {
		return h, nil
	}
	if !x.inRange(h.date) {
		return h, skip{"outside the import's date range"}
	}
	id, ok := x.contact(ref)
	if !ok {
		c.failf("contact", "contact_not_found", contactLabel+" "+ref+" not found")
	}
	h.contact = id
	if v := c.str("account"); v != "" {
		if aid, ok := x.account(v); ok {
			h.account = &aid
		} else {
			c.failf("account", "account_not_found", "account "+v+" not found")
		}
	}
	return h, nil
}

func importSalesPayment(x *executor, r *Record, c *rc) (string, error) {
	h, err := x.payHeader(r, c, "Customer")
	if err != nil || len(c.errs) > 0 {
		return "", err
	}
	key := keyOf(r)
	if _, ok := x.done("sales_payment", key); ok {
		return "skipped", nil
	}
	p := &sales.Payment{Date: datex.Of(h.date), ContactID: h.contact, AccountID: h.account, Reference: c.str("number"), Notes: c.str("notes"),
		PaymentMethod: paymentMethod(c.str("method"), func(m string) bool {
			for _, x := range sales.PaymentMethods {
				if x == m {
					return true
				}
			}
			return false
		})}
	sum := money.Zero
	for _, l := range r.Lines {
		ref := l.F["invoice"].V
		amt := c.numIn(l.F, l.Row, "amount")
		if d := c.numIn(l.F, l.Row, "discount"); !d.IsZero() {
			x.warn(l.F["discount"].Ref, "discount_ignored", "payment discounts are not imported; record them as a credit note")
		}
		id, ok := x.salesInvoice(ref)
		if !ok {
			c.fail(l.F, l.Row, "invoice", "invoice_not_found", "invoice "+ref+" not found")
			continue
		}
		c.lineRows = append(c.lineRows, l.Row)
		p.Lines = append(p.Lines, sales.PaymentLine{InvoiceID: id, Amount: amt})
		sum = sum.Add(amt)
	}
	if len(c.errs) > 0 {
		return "", nil
	}
	if h.total.GreaterThan(sum) {
		p.Amount = &h.total
	}
	if err := sales.SavePayment(x.ctx, x.q, p); err != nil {
		return "", err
	}
	return "created", x.record("sales_payment", key, p.ID)
}

func importPurchasePayment(x *executor, r *Record, c *rc) (string, error) {
	h, err := x.payHeader(r, c, "Supplier")
	if err != nil || len(c.errs) > 0 {
		return "", err
	}
	key := keyOf(r)
	if _, ok := x.done("purchase_payment", key); ok {
		return "skipped", nil
	}
	if h.account == nil {
		id, err := ledger.Mapped(x.ctx, x.q, "bank_default")
		if err != nil {
			return "", err
		}
		h.account = &id
	}
	p := &purchases.Payment{Date: datex.Of(h.date), SupplierID: h.contact, AccountID: *h.account, Reference: c.str("number"), Memo: c.str("notes"),
		Method: paymentMethod(c.str("method"), func(m string) bool {
			return m == "cash" || m == "bank_transfer" || m == "credit_card" || m == "other"
		})}
	sum := money.Zero
	for _, l := range r.Lines {
		ref := l.F["invoice"].V
		amt := c.numIn(l.F, l.Row, "amount")
		disc := c.numIn(l.F, l.Row, "discount")
		id, ok := x.purchaseBill(ref, h.contact)
		if !ok {
			c.fail(l.F, l.Row, "invoice", "bill_not_found", "bill "+ref+" not found")
			continue
		}
		c.lineRows = append(c.lineRows, l.Row)
		p.Allocations = append(p.Allocations, purchases.Allocation{BillID: id, Amount: amt, Discount: disc})
		sum = sum.Add(amt)
	}
	if len(c.errs) > 0 {
		return "", nil
	}
	p.Amount = sum
	if h.total.GreaterThan(sum) {
		p.Amount = h.total
	}
	if err := purchases.SavePayment(x.ctx, x.q, p); err != nil {
		return "", err
	}
	return "created", x.record("purchase_payment", key, p.ID)
}

func importJournal(x *executor, r *Record, c *rc) (string, error) {
	if c.str("date") == "" {
		c.failf("date", "required", "Date is required")
	}
	date := c.date("date")
	if len(c.errs) > 0 {
		return "", nil
	}
	if !x.inRange(date) {
		return "", skip{"outside the import's date range"}
	}
	key := keyOf(r)
	if _, ok := x.done("journal", key); ok {
		return "skipped", nil
	}
	var lines []ledger.JournalLineReq
	for _, l := range r.Lines {
		v := l.F["account"].V
		id, ok := x.account(v)
		if !ok {
			c.fail(l.F, l.Row, "account", "account_not_found", "account "+v+" not found")
			continue
		}
		jl := ledger.JournalLineReq{AccountID: id, Debit: c.numIn(l.F, l.Row, "debit"), Credit: c.numIn(l.F, l.Row, "credit"), Description: l.F["description"].V}
		if cv := l.F["contact"].V; cv != "" {
			if cid, ok := x.contact(cv); ok {
				jl.ContactID = &cid
			} else {
				x.warn(l.F["contact"].Ref, "contact_not_found", "contact "+cv+" not found; the line is kept without it")
			}
		}
		c.lineRows = append(c.lineRows, l.Row)
		lines = append(lines, jl)
	}
	if len(c.errs) > 0 {
		return "", nil
	}
	memo := c.str("memo")
	if n := c.str("number"); n != "" {
		memo = strings.TrimSpace(memo + " (" + n + ")")
	}
	id, err := ledger.PostManual(x.ctx, x.q, date, memo, lines)
	if err != nil {
		return "", err
	}
	return "created", x.record("journal", key, id)
}

// freeInvoiceNumber handles a source number already held by a void invoice
// (an import undone and run again): the new invoice gets the next Notulen
// number and keeps the source number as its reference, with a warning. A
// number held by a live invoice is left for SaveInvoice to refuse.
func (x *executor) freeInvoiceNumber(r *Record, inv *sales.Invoice) {
	if inv.Number == "" {
		return
	}
	var state string
	err := x.q.QueryRow(x.ctx, `SELECT state FROM sales_invoices WHERE business_id = $1 AND number = $2`, x.biz.ID, inv.Number).Scan(&state)
	if err != nil || state != "void" {
		return
	}
	x.warn(r.ref("number"), "number_renumbered", "invoice "+strconvQuote(inv.Number)+" belongs to a void invoice; renumbered, with the original number as reference")
	if inv.Reference != inv.Number && !strings.HasPrefix(inv.Reference, inv.Number+" ") {
		inv.Reference = strings.TrimSpace(inv.Number + " " + inv.Reference)
	}
	inv.Number = ""
}
