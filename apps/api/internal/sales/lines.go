package sales

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/contacts"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/items"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Line is a line of any sales document. Request fields are the item (or a
// free-text description), quantity and unit, price, discount and taxes (tax
// ids and/or a tax group; when both are absent the item's sales tax is
// used). The computed fields come from tax.Calculate and are stored as-is
// for the Coretax export.
type Line struct {
	ID          uuid.UUID    `json:"id"`
	ItemID      *uuid.UUID   `json:"item_id"`
	Description string       `json:"description"`
	Qty         money.D      `json:"qty"`
	UnitID      *uuid.UUID   `json:"unit_id"`
	BaseQty     money.D      `json:"base_qty"`
	UnitPrice   money.D      `json:"unit_price"`
	Discount    tax.Discount `json:"discount"`
	TaxIDs      []uuid.UUID  `json:"tax_ids"`
	TaxGroupID  *uuid.UUID   `json:"tax_group_id"`
	// AccountID overrides the revenue account (default: the item's income
	// account, else sales_revenue).
	AccountID   *uuid.UUID `json:"account_id"`
	WarehouseID *uuid.UUID `json:"warehouse_id"`

	Gross        money.D         `json:"gross"`
	LineDiscount money.D         `json:"line_discount"`
	DocDiscount  money.D         `json:"doc_discount"`
	Net          money.D         `json:"net"`
	DPP          money.D         `json:"dpp"`
	OtherDPP     money.D         `json:"other_dpp"`
	PPN          money.D         `json:"ppn"`
	PPnBM        money.D         `json:"ppnbm"`
	Total        money.D         `json:"total"`
	Taxes        []tax.TaxAmount `json:"taxes"`
	Cost         money.D         `json:"cost"`

	QuoteLineID    *uuid.UUID `json:"quote_line_id"`
	OrderLineID    *uuid.UUID `json:"order_line_id"`
	DeliveryLineID *uuid.UUID `json:"delivery_line_id"`
	InvoiceLineID  *uuid.UUID `json:"invoice_line_id"`

	item *sqlc.Item
}

// Totals are a priced document's computed totals.
type Totals struct {
	Subtotal      money.D         `json:"subtotal"`
	DiscountTotal money.D         `json:"discount_total"`
	DPP           money.D         `json:"dpp"`
	OtherDPP      money.D         `json:"other_dpp"`
	PPN           money.D         `json:"ppn"`
	PPnBM         money.D         `json:"ppnbm"`
	Total         money.D         `json:"total"`
	Withholding   money.D         `json:"withholding"`
	AmountDue     money.D         `json:"amount_due"`
	Taxes         []tax.TaxAmount `json:"taxes"`
}

// Doc is the header shared by quotes, orders and invoices.
type Doc struct {
	ID               uuid.UUID    `json:"id"`
	Number           string       `json:"number"`
	Date             datex.Date   `json:"date"`
	ContactID        uuid.UUID    `json:"contact_id"`
	ContactName      string       `json:"contact_name"`
	Reference        string       `json:"reference"`
	Notes            string       `json:"notes"`
	Terms            string       `json:"terms"`
	SalespersonID    *uuid.UUID   `json:"salesperson_id"`
	WarehouseID      *uuid.UUID   `json:"warehouse_id"`
	PricesIncludeTax *bool        `json:"prices_include_tax"`
	TransactionType  string       `json:"transaction_type"`
	TransactionCode  string       `json:"transaction_code"`
	Discount         tax.Discount `json:"discount"`
	Totals
	Lines []Line `json:"lines"`

	contact *sqlc.Contact
}

func (d *Doc) inclusive() bool { return d.PricesIncludeTax != nil && *d.PricesIncludeTax }

// validateHeader checks the parts every priced document needs.
func (d *Doc) validateHeader(f map[string]string) {
	if d.Date.IsZero() {
		f["date"] = "required"
	}
	if d.ContactID == uuid.Nil {
		f["contact_id"] = "required"
	}
	if len(d.Lines) == 0 {
		f["lines"] = "required"
	}
	for i, l := range d.Lines {
		if !l.Qty.IsPositive() {
			f[fmt.Sprintf("lines.%d.qty", i)] = "must_be_positive"
		}
		if l.ItemID == nil && strings.TrimSpace(l.Description) == "" {
			f[fmt.Sprintf("lines.%d.description", i)] = "required"
		}
	}
	if d.TransactionCode != "" {
		if _, ok := tax.TransactionCodeByCode(d.TransactionCode); !ok {
			f["transaction_code"] = "invalid_transaction_code"
		}
	}
	if d.TransactionType != "" && !tax.ValidSalesType(d.TransactionType) {
		f["transaction_type"] = "invalid_transaction_type"
	}
}

// loadContact loads the customer and fills defaults from it.
func (d *Doc) loadContact(ctx context.Context, q dbx.Querier) error {
	c, err := contacts.Get(ctx, q, tenancy.From(ctx).ID, d.ContactID)
	if err != nil {
		return httpjson.Invalid(map[string]string{"contact_id": "not_found"})
	}
	d.contact = &c
	d.ContactName = c.Name
	if d.PricesIncludeTax == nil {
		v := c.PricesIncludeTax
		d.PricesIncludeTax = &v
	}
	if d.TransactionType == "" {
		d.TransactionType = c.SalesTransactionType
	}
	if d.TransactionCode == "" {
		d.TransactionCode = c.SalesTransactionCode
	}
	return nil
}

// prepareLines loads items, fills descriptions, units, base quantities and
// default taxes, and resolves tax rates effective on date.
func prepareLines(ctx context.Context, q dbx.Querier, lines []Line, date time.Time) ([][]tax.Rate, error) {
	rates := make([][]tax.Rate, len(lines))
	for i := range lines {
		l := &lines[i]
		if l.ID == uuid.Nil {
			l.ID = uuid.New()
		}
		l.Description = strings.TrimSpace(l.Description)
		ids := append([]uuid.UUID{}, l.TaxIDs...)
		if l.ItemID != nil {
			it, err := items.Get(ctx, q, *l.ItemID)
			if err != nil {
				return nil, httpjson.Invalid(map[string]string{fmt.Sprintf("lines.%d.item_id", i): "not_found"})
			}
			l.item = &it
			if l.Description == "" {
				l.Description = it.Name
			}
			if l.UnitID == nil {
				l.UnitID = it.UnitID
			}
			bq, err := items.ToBaseQty(ctx, q, it, l.UnitID, l.Qty)
			if err != nil {
				var he *httpjson.Error
				if errors.As(err, &he) && he.Fields != nil {
					return nil, httpjson.Invalid(map[string]string{fmt.Sprintf("lines.%d.unit_id", i): "unit_not_on_item"})
				}
				return nil, err
			}
			l.BaseQty = bq
			if l.TaxIDs == nil && l.TaxGroupID == nil && it.SalesTaxID != nil {
				ids = append(ids, *it.SalesTaxID)
				l.TaxIDs = []uuid.UUID{*it.SalesTaxID}
			}
		} else {
			l.BaseQty = l.Qty
		}
		if l.TaxIDs == nil {
			l.TaxIDs = []uuid.UUID{}
		}
		if l.TaxGroupID != nil {
			g, err := tax.GroupTaxIDs(ctx, q, *l.TaxGroupID)
			if err != nil {
				return nil, err
			}
			ids = append(ids, g...)
		}
		r, err := tax.Rates(ctx, q, ids, date)
		if err != nil {
			var he *httpjson.Error
			if errors.As(err, &he) && he.Fields != nil {
				return nil, httpjson.Invalid(map[string]string{fmt.Sprintf("lines.%d.tax_ids", i): he.Fields["tax_ids"]})
			}
			return nil, err
		}
		rates[i] = r
	}
	return rates, nil
}

// compute prepares lines and runs tax.Calculate, storing the results on the
// lines and the document totals.
func (d *Doc) compute(ctx context.Context, q dbx.Querier) error {
	rates, err := prepareLines(ctx, q, d.Lines, d.Date.Time)
	if err != nil {
		return err
	}
	in := tax.Input{PricesIncludeTax: d.inclusive(), TransactionCode: d.TransactionCode, Discount: d.Discount}
	for i, l := range d.Lines {
		in.Lines = append(in.Lines, tax.LineInput{Qty: l.Qty, UnitPrice: l.UnitPrice, Discount: l.Discount, Taxes: rates[i]})
	}
	if err := tax.Validate(in); err != nil {
		var ie *tax.InputError
		if errors.As(err, &ie) {
			return httpjson.Invalid(map[string]string{ie.Field: ie.Code})
		}
		return err
	}
	res := tax.Calculate(in)
	for i := range d.Lines {
		l, r := &d.Lines[i], res.Lines[i]
		l.Gross, l.LineDiscount, l.DocDiscount, l.Net = r.Gross, r.LineDiscount, r.DocDiscount, r.Net
		l.DPP, l.OtherDPP, l.PPN, l.PPnBM, l.Total, l.Taxes = r.DPP, r.OtherDPP, r.PPN, r.PPnBM, r.Total, r.Taxes
	}
	d.Totals = Totals{Subtotal: res.Subtotal, DiscountTotal: res.Discount, DPP: res.DPP, OtherDPP: res.OtherDPP,
		PPN: res.PPN, PPnBM: res.PPnBM, Total: res.Total, Withholding: res.Withholding, AmountDue: res.AmountDue, Taxes: res.Taxes}
	return nil
}

// Line tables. Every one has the same columns (see migration 00400).
const (
	tQuoteLines    = "sales_quote_lines"
	tOrderLines    = "sales_order_lines"
	tDeliveryLines = "delivery_lines"
	tInvoiceLines  = "sales_invoice_lines"
	tReturnLines   = "sales_return_lines"
)

const lineCols = `id, line_no, item_id, description, qty, unit_id, base_qty, unit_price, discount_percent, discount_amount,
	tax_ids, tax_group_id, account_id, warehouse_id, gross, line_discount, doc_discount, net, dpp, other_dpp, ppn, ppnbm, total,
	taxes, cost, quote_line_id, order_line_id, delivery_line_id, invoice_line_id`

// writeLines replaces a document's lines, keeping line ids so links from
// later documents stay valid.
func writeLines(ctx context.Context, q dbx.Querier, table string, docID uuid.UUID, lines []Line) error {
	b := tenancy.From(ctx)
	if _, err := q.Exec(ctx, `DELETE FROM `+table+` WHERE doc_id = $1`, docID); err != nil {
		return err
	}
	for i := range lines {
		l := &lines[i]
		if l.ID == uuid.Nil {
			l.ID = uuid.New()
		}
		if l.Taxes == nil {
			l.Taxes = []tax.TaxAmount{}
		}
		if l.TaxIDs == nil {
			l.TaxIDs = []uuid.UUID{}
		}
		taxes, _ := json.Marshal(l.Taxes)
		if _, err := q.Exec(ctx, `INSERT INTO `+table+` (business_id, doc_id, `+lineCols+`)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31)`,
			b.ID, docID, l.ID, i+1, l.ItemID, l.Description, l.Qty, l.UnitID, l.BaseQty, l.UnitPrice, l.Discount.Percent, l.Discount.Amount,
			l.TaxIDs, l.TaxGroupID, l.AccountID, l.WarehouseID, l.Gross, l.LineDiscount, l.DocDiscount, l.Net, l.DPP, l.OtherDPP, l.PPN, l.PPnBM, l.Total,
			taxes, l.Cost, l.QuoteLineID, l.OrderLineID, l.DeliveryLineID, l.InvoiceLineID); err != nil {
			return fmt.Errorf("sales: write %s: %w", table, err)
		}
	}
	return nil
}

func scanLine(rows interface{ Scan(...any) error }) (Line, error) {
	var l Line
	var no int
	var taxes []byte
	err := rows.Scan(&l.ID, &no, &l.ItemID, &l.Description, &l.Qty, &l.UnitID, &l.BaseQty, &l.UnitPrice, &l.Discount.Percent, &l.Discount.Amount,
		&l.TaxIDs, &l.TaxGroupID, &l.AccountID, &l.WarehouseID, &l.Gross, &l.LineDiscount, &l.DocDiscount, &l.Net, &l.DPP, &l.OtherDPP, &l.PPN, &l.PPnBM, &l.Total,
		&taxes, &l.Cost, &l.QuoteLineID, &l.OrderLineID, &l.DeliveryLineID, &l.InvoiceLineID)
	if err == nil {
		l.Taxes = []tax.TaxAmount{}
		_ = json.Unmarshal(taxes, &l.Taxes)
	}
	return l, err
}

// readLines loads a document's lines in order.
func readLines(ctx context.Context, q dbx.Querier, table string, docID uuid.UUID) ([]Line, error) {
	rows, err := q.Query(ctx, `SELECT `+lineCols+` FROM `+table+` WHERE doc_id = $1 AND business_id = $2 ORDER BY line_no`, docID, tenancy.From(ctx).ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Line{}
	for rows.Next() {
		l, err := scanLine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// readLine loads one line of the business by id.
func readLine(ctx context.Context, q dbx.Querier, table string, id uuid.UUID) (Line, uuid.UUID, error) {
	var docID uuid.UUID
	row := q.QueryRow(ctx, `SELECT doc_id, `+lineCols+` FROM `+table+` WHERE id = $1 AND business_id = $2`, id, tenancy.From(ctx).ID)
	var l Line
	var no int
	var taxes []byte
	err := row.Scan(&docID, &l.ID, &no, &l.ItemID, &l.Description, &l.Qty, &l.UnitID, &l.BaseQty, &l.UnitPrice, &l.Discount.Percent, &l.Discount.Amount,
		&l.TaxIDs, &l.TaxGroupID, &l.AccountID, &l.WarehouseID, &l.Gross, &l.LineDiscount, &l.DocDiscount, &l.Net, &l.DPP, &l.OtherDPP, &l.PPN, &l.PPnBM, &l.Total,
		&taxes, &l.Cost, &l.QuoteLineID, &l.OrderLineID, &l.DeliveryLineID, &l.InvoiceLineID)
	if err == nil {
		l.Taxes = []tax.TaxAmount{}
		_ = json.Unmarshal(taxes, &l.Taxes)
	}
	return l, docID, err
}

// consumption describes how much of a source line later documents used.
type consumption struct {
	childLines, childHeader, link, extra string
}

var (
	// quote line -> order lines
	quoteOrdered = consumption{tOrderLines, "sales_orders", "quote_line_id", ""}
	// order line -> delivery lines
	orderDelivered = consumption{tDeliveryLines, "deliveries", "order_line_id", ""}
	// order line -> invoice lines that did not come through a delivery
	orderInvoicedDirect = consumption{tInvoiceLines, "sales_invoices", "order_line_id", " AND c.delivery_line_id IS NULL"}
	// order line -> every invoice line
	orderInvoiced = consumption{tInvoiceLines, "sales_invoices", "order_line_id", ""}
	// delivery line -> invoice lines
	deliveryInvoiced = consumption{tInvoiceLines, "sales_invoices", "delivery_line_id", ""}
	// invoice line -> return lines
	invoiceReturned = consumption{tReturnLines, "sales_returns", "invoice_line_id", ""}
)

// used sums the quantity later documents (not void, not excludeDoc) took
// from each of ids.
func (c consumption) used(ctx context.Context, q dbx.Querier, ids []uuid.UUID, excludeDoc uuid.UUID) (map[uuid.UUID]money.D, error) {
	out := map[uuid.UUID]money.D{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `
		SELECT c.`+c.link+`, sum(c.qty) FROM `+c.childLines+` c JOIN `+c.childHeader+` h ON h.id = c.doc_id
		WHERE c.business_id = $1 AND c.`+c.link+` = ANY($2) AND h.state <> 'void' AND h.id <> $3`+c.extra+`
		GROUP BY c.`+c.link, tenancy.From(ctx).ID, ids, excludeDoc)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var v money.D
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		out[id] = v
	}
	return out, rows.Err()
}

// usedOne is used for a single line.
func (c consumption) usedOne(ctx context.Context, q dbx.Querier, id, excludeDoc uuid.UUID) (money.D, error) {
	m, err := c.used(ctx, q, []uuid.UUID{id}, excludeDoc)
	if err != nil {
		return money.Zero, err
	}
	if v, ok := m[id]; ok {
		return v, nil
	}
	return money.Zero, nil
}

// orderUnshipped is what of an order line is neither delivered nor invoiced
// directly: the quantity a new delivery or a direct invoice may still take.
func orderUnshipped(ctx context.Context, q dbx.Querier, l Line, excludeDoc uuid.UUID) (money.D, error) {
	del, err := orderDelivered.usedOne(ctx, q, l.ID, excludeDoc)
	if err != nil {
		return money.Zero, err
	}
	inv, err := orderInvoicedDirect.usedOne(ctx, q, l.ID, excludeDoc)
	if err != nil {
		return money.Zero, err
	}
	return l.Qty.Sub(del).Sub(inv), nil
}

// copyLine makes a new line from a source line with qty, keeping item, unit,
// price, discount and taxes.
func copyLine(src Line, qty money.D) Line {
	l := Line{ItemID: src.ItemID, Description: src.Description, Qty: qty, UnitID: src.UnitID, UnitPrice: src.UnitPrice,
		Discount: src.Discount, TaxIDs: append([]uuid.UUID{}, src.TaxIDs...), TaxGroupID: src.TaxGroupID, AccountID: src.AccountID,
		WarehouseID: src.WarehouseID, QuoteLineID: src.QuoteLineID, OrderLineID: src.OrderLineID, DeliveryLineID: src.DeliveryLineID}
	// A percent discount scales with qty; an amount discount is prorated.
	if l.Discount.Percent.IsZero() && !l.Discount.Amount.IsZero() && src.Qty.IsPositive() && !qty.Equal(src.Qty) {
		l.Discount.Amount = money.Round2(src.Discount.Amount.Mul(qty).Div(src.Qty))
	}
	return l
}

// ConvertLine picks a source line and a quantity when converting a document;
// Qty zero means everything remaining.
type ConvertLine struct {
	SourceLineID uuid.UUID `json:"source_line_id"`
	Qty          money.D   `json:"qty"`
}

// pickLines turns remaining quantities into the lines a conversion takes.
// remaining is keyed by source line id; want selects lines (empty = all with
// something remaining).
func pickLines(src []Line, remaining map[uuid.UUID]money.D, want []ConvertLine, link func(*Line, uuid.UUID)) ([]Line, error) {
	var out []Line
	if len(want) == 0 {
		for _, s := range src {
			if r := remaining[s.ID]; r.IsPositive() {
				l := copyLine(s, r)
				link(&l, s.ID)
				out = append(out, l)
			}
		}
	} else {
		byID := map[uuid.UUID]Line{}
		for _, s := range src {
			byID[s.ID] = s
		}
		for i, w := range want {
			s, ok := byID[w.SourceLineID]
			if !ok {
				return nil, httpjson.Invalid(map[string]string{fmt.Sprintf("lines.%d.source_line_id", i): "not_found"})
			}
			qty := w.Qty
			if qty.IsZero() {
				qty = remaining[s.ID]
			}
			if qty.GreaterThan(remaining[s.ID]) {
				return nil, httpjson.Invalid(map[string]string{fmt.Sprintf("lines.%d.qty", i): "exceeds_remaining"})
			}
			if !qty.IsPositive() {
				continue
			}
			l := copyLine(s, qty)
			link(&l, s.ID)
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		return nil, httpjson.Conflict("nothing_remaining", "every line of this document has already been converted")
	}
	return out, nil
}
