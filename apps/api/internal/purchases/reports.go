package purchases

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// --- document lists ---

// ListFilter filters document lists. Zero values mean no filter.
type ListFilter struct {
	From, To   time.Time
	SupplierID *uuid.UUID
	Status     string
	Query      string // number, supplier name or reference contains
	Unpaid     bool   // bills only: open or partial
	Limit      int
}

// DocRow is a row of a document list.
type DocRow struct {
	ID           uuid.UUID   `json:"id"`
	Number       string      `json:"number"`
	Date         datex.Date  `json:"date"`
	DueDate      *datex.Date `json:"due_date,omitempty"`
	SupplierID   uuid.UUID   `json:"supplier_id"`
	SupplierName string      `json:"supplier_name"`
	Reference    string      `json:"reference"`
	Status       string      `json:"status"`
	Total        money.D     `json:"total"`
	Balance      *money.D    `json:"balance,omitempty"`
	// Bills only: tax base, PPN and whether the PPN is creditable.
	DPP           *money.D `json:"dpp,omitempty"`
	PPN           *money.D `json:"ppn,omitempty"`
	PPNCreditable *bool    `json:"ppn_creditable,omitempty"`
}

type listSpec struct {
	table, ref, total, due, balance string
	tax                             bool
}

var listSpecs = map[string]listSpec{
	"purchase_orders":   {"purchase_orders", "supplier_ref", "total", "expected_date", "", false},
	"goods_receipts":    {"goods_receipts", "supplier_ref", "total", "", "", false},
	"purchase_bills":    {"purchase_bills", "supplier_invoice_number", "total", "due_date", "d.balance", true},
	"purchase_payments": {"purchase_payments", "reference", "amount", "", "", false},
	"purchase_deposits": {"purchase_deposits", "reference", "amount", "", "d.amount - d.applied", false},
	"purchase_returns":  {"purchase_returns", "return_note_number", "total", "", "", false},
	"invoice_exchanges": {"invoice_exchanges", "memo", "total", "planned_payment_date", "", false},
}

// List returns documents of a table ("purchase_bills", ...) matching f,
// newest first.
func List(ctx context.Context, q dbx.Querier, table string, f ListFilter) ([]DocRow, error) {
	s, ok := listSpecs[table]
	if !ok {
		return nil, fmt.Errorf("purchases.List: unknown table %s", table)
	}
	due, bal, taxCols := "NULL::date", "NULL::numeric", "NULL::numeric, NULL::numeric, NULL::boolean"
	if s.tax {
		taxCols = "d.dpp, d.ppn, d.ppn_creditable"
	}
	if s.due != "" {
		due = "d." + s.due
	}
	if s.balance != "" {
		bal = s.balance
	}
	args := []any{tenancy.From(ctx).ID}
	where := []string{"d.business_id = $1"}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
	}
	if !f.From.IsZero() {
		add("d.date >= ?", f.From)
	}
	if !f.To.IsZero() {
		add("d.date <= ?", f.To)
	}
	if f.SupplierID != nil {
		add("d.supplier_id = ?", *f.SupplierID)
	}
	if f.Status != "" {
		add("d.status = ?", f.Status)
	}
	if f.Unpaid && table == "purchase_bills" {
		where = append(where, "d.status IN ('open','partial')")
	}
	if f.Query != "" {
		args = append(args, "%"+f.Query+"%")
		p := fmt.Sprintf("$%d", len(args))
		where = append(where, "(d.number ILIKE "+p+" OR c.name ILIKE "+p+" OR d."+s.ref+" ILIKE "+p+")")
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	rows, err := q.Query(ctx, fmt.Sprintf(`
		SELECT d.id, d.number, d.date, %s, d.supplier_id, c.name, d.%s, d.status, d.%s, %s, %s
		FROM %s d JOIN contacts c ON c.id = d.supplier_id
		WHERE %s ORDER BY d.date DESC, d.number DESC LIMIT %d`, due, s.ref, s.total, bal, taxCols, s.table, strings.Join(where, " AND "), limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DocRow{}
	for rows.Next() {
		var r DocRow
		var d *time.Time
		var b *money.D
		if err := rows.Scan(&r.ID, &r.Number, &r.Date.Time, &d, &r.SupplierID, &r.SupplierName, &r.Reference, &r.Status, &r.Total, &b, &r.DPP, &r.PPN, &r.PPNCreditable); err != nil {
			return nil, err
		}
		if d != nil {
			x := datex.Of(*d)
			r.DueDate = &x
		}
		r.Balance = b
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- labels ---

func lbl(lang, id, en string) string {
	if lang == "en" {
		return en
	}
	return id
}

func langOf(ctx context.Context, lang string) string {
	if lang == "" {
		lang = tenancy.From(ctx).Locale
	}
	if lang != "en" {
		lang = "id"
	}
	return lang
}

func dateText(t time.Time) string { return t.Format("02/01/2006") }

func newReport(ctx context.Context, kind, title, period, lang, file string, cols []export.Column) *export.Report {
	return &export.Report{Kind: kind, Title: title, Business: tenancy.From(ctx).Name, Period: period, Lang: lang, Columns: cols,
		Rows: []export.Row{}, Totals: []export.Row{}, FileName: export.SafeFileName(file), GeneratedAt: time.Now()}
}

// --- AP ageing ---

// AgeingBill is a bill's open balance as of a date with its age bucket.
type AgeingBill struct {
	BillID                uuid.UUID  `json:"bill_id"`
	Number                string     `json:"number"`
	SupplierInvoiceNumber string     `json:"supplier_invoice_number"`
	SupplierID            uuid.UUID  `json:"supplier_id"`
	SupplierName          string     `json:"supplier_name"`
	Date                  datex.Date `json:"date"`
	DueDate               datex.Date `json:"due_date"`
	DaysOverdue           int        `json:"days_overdue"`
	Bucket                int        `json:"bucket"` // 0 current, 1: 1-30, 2: 31-60, 3: 61-90, 4: >90
	Balance               money.D    `json:"balance"`
}

// AgeingBuckets are the bucket labels (index = AgeingBill.Bucket).
var AgeingBuckets = []struct{ ID, En string }{{"Belum jatuh tempo", "Current"}, {"1-30 hari", "1-30 days"},
	{"31-60 hari", "31-60 days"}, {"61-90 hari", "61-90 days"}, {"> 90 hari", "Over 90 days"}}

// APAgeing returns every bill with an open balance as of asOf (payments,
// down payment applications and returns dated after asOf are ignored).
func APAgeing(ctx context.Context, q dbx.Querier, asOf time.Time, supplierID *uuid.UUID) ([]AgeingBill, error) {
	rows, err := q.Query(ctx, `
		SELECT * FROM (
			SELECT b.id, b.number, b.supplier_invoice_number, b.supplier_id, c.name, b.date, b.due_date,
				b.amount_due
				- COALESCE((SELECT sum(a.amount + a.discount + a.withheld) FROM purchase_payment_allocations a JOIN purchase_payments p ON p.id = a.payment_id
					WHERE a.bill_id = b.id AND p.status <> 'void' AND p.date <= $2), 0)
				- COALESCE((SELECT sum(amount) FROM purchase_deposit_applications WHERE bill_id = b.id AND date <= $2), 0)
				- COALESCE((SELECT sum(applied_to_bill) FROM purchase_returns WHERE bill_id = b.id AND status <> 'void' AND date <= $2), 0) AS open
			FROM purchase_bills b JOIN contacts c ON c.id = b.supplier_id
			WHERE b.business_id = $1 AND b.status <> 'void' AND b.date <= $2 AND ($3::uuid IS NULL OR b.supplier_id = $3)
		) x WHERE open <> 0 ORDER BY name, due_date, number`, tenancy.From(ctx).ID, asOf, supplierID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgeingBill{}
	for rows.Next() {
		var a AgeingBill
		if err := rows.Scan(&a.BillID, &a.Number, &a.SupplierInvoiceNumber, &a.SupplierID, &a.SupplierName, &a.Date.Time, &a.DueDate.Time, &a.Balance); err != nil {
			return nil, err
		}
		a.DaysOverdue = int(asOf.Sub(a.DueDate.Time).Hours() / 24)
		switch d := a.DaysOverdue; {
		case d <= 0:
			a.Bucket = 0
		case d <= 30:
			a.Bucket = 1
		case d <= 60:
			a.Bucket = 2
		case d <= 90:
			a.Bucket = 3
		default:
			a.Bucket = 4
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func bucketCols(lang string) []export.Column {
	cols := []export.Column{}
	for i, b := range AgeingBuckets {
		cols = append(cols, export.Column{Key: fmt.Sprintf("b%d", i), Label: lbl(lang, b.ID, b.En), Type: export.Money})
	}
	return append(cols, export.Column{Key: "total", Label: "Total", Type: export.Money})
}

func bucketValues(v [5]money.D) []any {
	out := make([]any, 0, 6)
	t := money.Zero
	for _, x := range v {
		out = append(out, x)
		t = t.Add(x)
	}
	return append(out, t)
}

// APAgeingReport is the AP ageing summary (per supplier) or detail (per bill).
func APAgeingReport(ctx context.Context, q dbx.Querier, asOf time.Time, detail bool, lang string) (*export.Report, error) {
	lang = langOf(ctx, lang)
	bills, err := APAgeing(ctx, q, asOf, nil)
	if err != nil {
		return nil, err
	}
	period := lbl(lang, "Per ", "As of ") + dateText(asOf)
	var grand [5]money.D
	for i := range grand {
		grand[i] = money.Zero
	}
	if detail {
		cols := append([]export.Column{{Key: "supplier", Label: lbl(lang, "Pemasok", "Supplier"), Type: export.Text},
			{Key: "number", Label: lbl(lang, "Nomor", "Number"), Type: export.Text},
			{Key: "due_date", Label: lbl(lang, "Jatuh tempo", "Due date"), Type: export.Date}}, bucketCols(lang)...)
		rep := newReport(ctx, "ap_ageing_detail", lbl(lang, "Umur Utang (Rinci)", "AP Ageing Detail"), period, lang, "Umur_Utang_Rinci_"+asOf.Format("2006-01-02"), cols)
		rep.Landscape = true
		for _, b := range bills {
			var v [5]money.D
			for i := range v {
				v[i] = money.Zero
			}
			v[b.Bucket] = b.Balance
			grand[b.Bucket] = grand[b.Bucket].Add(b.Balance)
			rep.Add(export.Row{Kind: export.KindLine, Values: append([]any{b.SupplierName, b.Number, b.DueDate.Time}, bucketValues(v)...)})
		}
		rep.Totals = append(rep.Totals, export.Row{Kind: export.KindTotal, Bold: true, Values: append([]any{"Total", nil, nil}, bucketValues(grand)...)})
		return rep, nil
	}
	cols := append([]export.Column{{Key: "supplier", Label: lbl(lang, "Pemasok", "Supplier"), Type: export.Text}}, bucketCols(lang)...)
	rep := newReport(ctx, "ap_ageing_summary", lbl(lang, "Umur Utang", "AP Ageing Summary"), period, lang, "Umur_Utang_"+asOf.Format("2006-01-02"), cols)
	type agg struct {
		name string
		v    [5]money.D
	}
	var order []uuid.UUID
	by := map[uuid.UUID]*agg{}
	for _, b := range bills {
		a, ok := by[b.SupplierID]
		if !ok {
			a = &agg{name: b.SupplierName}
			for i := range a.v {
				a.v[i] = money.Zero
			}
			by[b.SupplierID] = a
			order = append(order, b.SupplierID)
		}
		a.v[b.Bucket] = a.v[b.Bucket].Add(b.Balance)
		grand[b.Bucket] = grand[b.Bucket].Add(b.Balance)
	}
	for _, id := range order {
		rep.Add(export.Row{Kind: export.KindLine, Values: append([]any{by[id].name}, bucketValues(by[id].v)...)})
	}
	rep.Totals = append(rep.Totals, export.Row{Kind: export.KindTotal, Bold: true, Values: append([]any{"Total"}, bucketValues(grand)...)})
	return rep, nil
}

// --- purchases by supplier / item ---

// PurchasesBySupplier totals bills (and returns) per supplier in [from, to].
func PurchasesBySupplier(ctx context.Context, q dbx.Querier, from, to time.Time, lang string) (*export.Report, error) {
	lang = langOf(ctx, lang)
	rows, err := q.Query(ctx, `
		SELECT c.name, count(*), sum(b.dpp), sum(b.ppn), sum(b.total),
			COALESCE((SELECT sum(r.total) FROM purchase_returns r WHERE r.supplier_id = b.supplier_id AND r.status <> 'void' AND r.date BETWEEN $2 AND $3), 0)
		FROM purchase_bills b JOIN contacts c ON c.id = b.supplier_id
		WHERE b.business_id = $1 AND b.status <> 'void' AND b.date BETWEEN $2 AND $3
		GROUP BY b.supplier_id, c.name ORDER BY sum(b.total) DESC, c.name`, tenancy.From(ctx).ID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rep := newReport(ctx, "purchases_by_supplier", lbl(lang, "Pembelian per Pemasok", "Purchases by Supplier"), dateText(from)+" - "+dateText(to), lang,
		"Pembelian_per_Pemasok_"+from.Format("2006-01-02")+"_"+to.Format("2006-01-02"), []export.Column{
			{Key: "supplier", Label: lbl(lang, "Pemasok", "Supplier"), Type: export.Text},
			{Key: "bills", Label: lbl(lang, "Jumlah tagihan", "Bills"), Type: export.Number},
			{Key: "dpp", Label: "DPP", Type: export.Money}, {Key: "ppn", Label: "PPN", Type: export.Money},
			{Key: "total", Label: "Total", Type: export.Money}, {Key: "returns", Label: lbl(lang, "Retur", "Returns"), Type: export.Money},
			{Key: "net", Label: lbl(lang, "Bersih", "Net"), Type: export.Money}})
	tot := [5]money.D{money.Zero, money.Zero, money.Zero, money.Zero, money.Zero}
	for rows.Next() {
		var name string
		var n int64
		var dpp, ppn, total, ret money.D
		if err := rows.Scan(&name, &n, &dpp, &ppn, &total, &ret); err != nil {
			return nil, err
		}
		net := total.Sub(ret)
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{name, decimal.NewFromInt(n), dpp, ppn, total, ret, net}})
		for i, v := range []money.D{dpp, ppn, total, ret, net} {
			tot[i] = tot[i].Add(v)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rep.Totals = append(rep.Totals, export.Row{Kind: export.KindTotal, Bold: true, Values: []any{"Total", nil, tot[0], tot[1], tot[2], tot[3], tot[4]}})
	return rep, nil
}

// PurchasesByItem totals billed item lines per item in [from, to]
// (quantities in base units).
func PurchasesByItem(ctx context.Context, q dbx.Querier, from, to time.Time, lang string) (*export.Report, error) {
	lang = langOf(ctx, lang)
	rows, err := q.Query(ctx, `
		SELECT i.code, i.name, sum(l.base_qty), sum(l.dpp), sum(l.cost), sum(l.qty_returned * l.base_qty / l.qty)
		FROM purchase_bill_lines l JOIN purchase_bills b ON b.id = l.bill_id JOIN items i ON i.id = l.item_id
		WHERE b.business_id = $1 AND b.status <> 'void' AND b.date BETWEEN $2 AND $3
		GROUP BY i.id, i.code, i.name ORDER BY sum(l.dpp) DESC, i.code`, tenancy.From(ctx).ID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rep := newReport(ctx, "purchases_by_item", lbl(lang, "Pembelian per Barang", "Purchases by Item"), dateText(from)+" - "+dateText(to), lang,
		"Pembelian_per_Barang_"+from.Format("2006-01-02")+"_"+to.Format("2006-01-02"), []export.Column{
			{Key: "code", Label: lbl(lang, "Kode", "Code"), Type: export.Text}, {Key: "item", Label: lbl(lang, "Barang", "Item"), Type: export.Text},
			{Key: "qty", Label: lbl(lang, "Kuantitas", "Quantity"), Type: export.Number}, {Key: "returned", Label: lbl(lang, "Diretur", "Returned"), Type: export.Number},
			{Key: "dpp", Label: "DPP", Type: export.Money}, {Key: "cost", Label: lbl(lang, "Biaya", "Cost"), Type: export.Money},
			{Key: "avg", Label: lbl(lang, "Rata-rata per unit", "Average per unit"), Type: export.Money}})
	td, tc := money.Zero, money.Zero
	for rows.Next() {
		var code, name string
		var qty, dpp, cost, ret money.D
		if err := rows.Scan(&code, &name, &qty, &dpp, &cost, &ret); err != nil {
			return nil, err
		}
		avg := money.Zero
		if qty.IsPositive() {
			avg = money.Round2(dpp.Div(qty))
		}
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{code, name, qty, ret.Round(4), dpp, cost, avg}})
		td, tc = td.Add(dpp), tc.Add(cost)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rep.Totals = append(rep.Totals, export.Row{Kind: export.KindTotal, Bold: true, Values: []any{"Total", nil, nil, nil, td, tc, nil}})
	return rep, nil
}

// OutstandingOrders lists order lines still to receive or bill.
func OutstandingOrders(ctx context.Context, q dbx.Querier, lang string) (*export.Report, error) {
	lang = langOf(ctx, lang)
	rows, err := q.Query(ctx, `
		SELECT o.number, o.date, c.name, l.description, l.qty, l.qty_received, l.qty_billed, l.unit_cost
		FROM purchase_order_lines l JOIN purchase_orders o ON o.id = l.order_id JOIN contacts c ON c.id = o.supplier_id
		WHERE o.business_id = $1 AND o.status IN ('open','partial','received') AND (l.qty_received < l.qty OR l.qty_billed < l.qty)
		ORDER BY o.date, o.number, l.line_no`, tenancy.From(ctx).ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rep := newReport(ctx, "outstanding_purchase_orders", lbl(lang, "Pesanan Pembelian Belum Selesai", "Outstanding Purchase Orders"),
		lbl(lang, "Per ", "As of ")+dateText(time.Now()), lang, "Pesanan_Pembelian_Terbuka", []export.Column{
			{Key: "number", Label: lbl(lang, "Nomor", "Number"), Type: export.Text}, {Key: "date", Label: lbl(lang, "Tanggal", "Date"), Type: export.Date},
			{Key: "supplier", Label: lbl(lang, "Pemasok", "Supplier"), Type: export.Text}, {Key: "item", Label: lbl(lang, "Barang", "Item"), Type: export.Text},
			{Key: "ordered", Label: lbl(lang, "Dipesan", "Ordered"), Type: export.Number}, {Key: "received", Label: lbl(lang, "Diterima", "Received"), Type: export.Number},
			{Key: "billed", Label: lbl(lang, "Ditagih", "Billed"), Type: export.Number}, {Key: "to_receive", Label: lbl(lang, "Sisa terima", "To receive"), Type: export.Number},
			{Key: "value", Label: lbl(lang, "Nilai sisa", "Open value"), Type: export.Money}})
	rep.Landscape = true
	total := money.Zero
	for rows.Next() {
		var number, sup, desc string
		var date time.Time
		var qty, rec, billed, cost money.D
		if err := rows.Scan(&number, &date, &sup, &desc, &qty, &rec, &billed, &cost); err != nil {
			return nil, err
		}
		toReceive := qty.Sub(rec)
		if toReceive.IsNegative() {
			toReceive = money.Zero
		}
		open := qty.Sub(billed)
		val := money.Round2(open.Mul(cost))
		total = total.Add(val)
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{number, date, sup, desc, qty, rec, billed, toReceive, val}})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rep.Totals = append(rep.Totals, export.Row{Kind: export.KindTotal, Bold: true, Values: []any{"Total", nil, nil, nil, nil, nil, nil, nil, total}})
	return rep, nil
}

// GRNILine is a receipt line not yet (fully) billed as of a date.
type GRNILine struct {
	ReceiptID     uuid.UUID  `json:"receipt_id"`
	ReceiptNumber string     `json:"receipt_number"`
	Date          datex.Date `json:"date"`
	SupplierName  string     `json:"supplier_name"`
	Description   string     `json:"description"`
	Received      money.D    `json:"received"`
	Billed        money.D    `json:"billed"`
	Open          money.D    `json:"open"`
}

// GRNI lists goods received not invoiced as of asOf. Its total equals the
// balance of the grni account on that date.
func GRNI(ctx context.Context, q dbx.Querier, asOf time.Time) ([]GRNILine, money.D, error) {
	rows, err := q.Query(ctx, `
		SELECT * FROM (
			SELECT g.id, g.number, g.date, c.name, rl.description, rl.total,
				COALESCE((SELECT sum(bl.grni_amount) FROM purchase_bill_lines bl JOIN purchase_bills b ON b.id = bl.bill_id
					WHERE bl.receipt_line_id = rl.id AND b.status <> 'void' AND b.date <= $2), 0) AS billed
			FROM goods_receipt_lines rl JOIN goods_receipts g ON g.id = rl.receipt_id JOIN contacts c ON c.id = g.supplier_id
			WHERE g.business_id = $1 AND g.status <> 'void' AND g.date <= $2
		) x WHERE total <> billed ORDER BY date, number`, tenancy.From(ctx).ID, asOf)
	if err != nil {
		return nil, money.Zero, err
	}
	defer rows.Close()
	out := []GRNILine{}
	total := money.Zero
	for rows.Next() {
		var l GRNILine
		if err := rows.Scan(&l.ReceiptID, &l.ReceiptNumber, &l.Date.Time, &l.SupplierName, &l.Description, &l.Received, &l.Billed); err != nil {
			return nil, money.Zero, err
		}
		l.Open = l.Received.Sub(l.Billed)
		total = total.Add(l.Open)
		out = append(out, l)
	}
	return out, total, rows.Err()
}

// GRNIReport renders GRNI.
func GRNIReport(ctx context.Context, q dbx.Querier, asOf time.Time, lang string) (*export.Report, error) {
	lang = langOf(ctx, lang)
	lines, total, err := GRNI(ctx, q, asOf)
	if err != nil {
		return nil, err
	}
	rep := newReport(ctx, "grni", lbl(lang, "Barang Diterima Belum Ditagih", "Goods Received Not Invoiced"), lbl(lang, "Per ", "As of ")+dateText(asOf),
		lang, "Barang_Belum_Ditagih_"+asOf.Format("2006-01-02"), []export.Column{
			{Key: "number", Label: lbl(lang, "Penerimaan", "Receipt"), Type: export.Text}, {Key: "date", Label: lbl(lang, "Tanggal", "Date"), Type: export.Date},
			{Key: "supplier", Label: lbl(lang, "Pemasok", "Supplier"), Type: export.Text}, {Key: "item", Label: lbl(lang, "Barang", "Item"), Type: export.Text},
			{Key: "received", Label: lbl(lang, "Nilai diterima", "Received"), Type: export.Money}, {Key: "billed", Label: lbl(lang, "Ditagih", "Billed"), Type: export.Money},
			{Key: "open", Label: lbl(lang, "Belum ditagih", "Not billed"), Type: export.Money}})
	for _, l := range lines {
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{l.ReceiptNumber, l.Date.Time, l.SupplierName, l.Description, l.Received, l.Billed, l.Open}})
	}
	rep.Totals = append(rep.Totals, export.Row{Kind: export.KindTotal, Bold: true, Values: []any{"Total", nil, nil, nil, nil, nil, total}})
	return rep, nil
}

// Withholdings lists PPh withheld on bills dated in [from, to], optionally
// for one object code.
func Withholdings(ctx context.Context, q dbx.Querier, from, to time.Time, objectCode string) ([]WithholdingRow, error) {
	return listWithholdings(ctx, q, `w.date BETWEEN $2 AND $3 AND ($4 = '' OR w.object_code = $4)`, from, to, objectCode)
}

// WithholdingReport renders Withholdings.
func WithholdingReport(ctx context.Context, q dbx.Querier, from, to time.Time, objectCode, lang string) (*export.Report, error) {
	lang = langOf(ctx, lang)
	ws, err := Withholdings(ctx, q, from, to, objectCode)
	if err != nil {
		return nil, err
	}
	rep := newReport(ctx, "pph_withheld", lbl(lang, "Daftar PPh Dipotong", "Income Tax Withheld"), dateText(from)+" - "+dateText(to), lang,
		"PPh_Dipotong_"+from.Format("2006-01-02")+"_"+to.Format("2006-01-02"), []export.Column{
			{Key: "date", Label: lbl(lang, "Tanggal", "Date"), Type: export.Date}, {Key: "bill", Label: lbl(lang, "Tagihan", "Bill"), Type: export.Text},
			{Key: "supplier", Label: lbl(lang, "Pemasok", "Supplier"), Type: export.Text}, {Key: "npwp", Label: "NPWP", Type: export.Text},
			{Key: "kind", Label: lbl(lang, "Jenis", "Kind"), Type: export.Text}, {Key: "object_code", Label: lbl(lang, "Kode objek", "Object code"), Type: export.Text},
			{Key: "rate", Label: lbl(lang, "Tarif %", "Rate %"), Type: export.Number}, {Key: "base", Label: "DPP", Type: export.Money},
			{Key: "amount", Label: lbl(lang, "PPh", "Tax"), Type: export.Money}, {Key: "slip", Label: lbl(lang, "No. bukti potong", "Slip number"), Type: export.Text}})
	rep.Landscape = true
	tb, ta := money.Zero, money.Zero
	for _, w := range ws {
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{w.Date.Time, w.BillNumber, w.SupplierName, w.SupplierNPWP, w.Kind, w.ObjectCode, w.Rate, w.Base, w.Amount, w.SlipNumber}})
		tb, ta = tb.Add(w.Base), ta.Add(w.Amount)
	}
	rep.Totals = append(rep.Totals, export.Row{Kind: export.KindTotal, Bold: true, Values: []any{"Total", nil, nil, nil, nil, nil, nil, tb, ta, nil}})
	return rep, nil
}

// StatementLine is one line of a supplier statement (AP movements).
type StatementLine struct {
	Date         datex.Date `json:"date"`
	SourceType   string     `json:"source_type"`
	SourceNumber string     `json:"source_number"`
	Description  string     `json:"description"`
	Billed       money.D    `json:"billed"` // credit to AP
	Paid         money.D    `json:"paid"`   // debit to AP
	Balance      money.D    `json:"balance"`
}

// SupplierStatement returns the supplier's opening AP balance at from and
// the AP movements in [from, to] with a running balance (owed to supplier
// positive).
func SupplierStatement(ctx context.Context, q dbx.Querier, supplierID uuid.UUID, from, to time.Time) (money.D, []StatementLine, error) {
	b := tenancy.From(ctx)
	var opening money.D
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(sum(l.credit - l.debit), 0) FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 AND l.contact_id = $2 AND a.category = 'payable' AND e.date < $3`, b.ID, supplierID, from).Scan(&opening); err != nil {
		return opening, nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT e.date, e.source_type, e.source_number, l.description, l.credit, l.debit
		FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 AND l.contact_id = $2 AND a.category = 'payable' AND e.date BETWEEN $3 AND $4
		ORDER BY e.date, e.created_at, e.number, l.line_no`, b.ID, supplierID, from, to)
	if err != nil {
		return opening, nil, err
	}
	defer rows.Close()
	out := []StatementLine{}
	run := opening
	for rows.Next() {
		var s StatementLine
		if err := rows.Scan(&s.Date.Time, &s.SourceType, &s.SourceNumber, &s.Description, &s.Billed, &s.Paid); err != nil {
			return opening, nil, err
		}
		run = run.Add(s.Billed).Sub(s.Paid)
		s.Balance = run
		out = append(out, s)
	}
	return opening, out, rows.Err()
}

// StatementReport renders SupplierStatement.
func StatementReport(ctx context.Context, q dbx.Querier, supplierID uuid.UUID, from, to time.Time, lang string) (*export.Report, error) {
	lang = langOf(ctx, lang)
	sup, err := supplier(ctx, q, supplierID)
	if err != nil {
		return nil, err
	}
	opening, lines, err := SupplierStatement(ctx, q, supplierID, from, to)
	if err != nil {
		return nil, err
	}
	rep := newReport(ctx, "supplier_statement", lbl(lang, "Laporan Utang Pemasok", "Supplier Statement")+" - "+sup.Name, dateText(from)+" - "+dateText(to), lang,
		"Laporan_Pemasok_"+sup.Name, []export.Column{
			{Key: "date", Label: lbl(lang, "Tanggal", "Date"), Type: export.Date}, {Key: "number", Label: lbl(lang, "Nomor", "Number"), Type: export.Text},
			{Key: "description", Label: lbl(lang, "Keterangan", "Description"), Type: export.Text},
			{Key: "billed", Label: lbl(lang, "Tagihan", "Billed"), Type: export.Money}, {Key: "paid", Label: lbl(lang, "Pembayaran", "Paid"), Type: export.Money},
			{Key: "balance", Label: lbl(lang, "Saldo", "Balance"), Type: export.Money}})
	rep.Add(export.Row{Kind: export.KindLine, Bold: true, Values: []any{from, nil, lbl(lang, "Saldo awal", "Opening balance"), nil, nil, opening}})
	bill, paid := money.Zero, money.Zero
	closing := opening
	for _, l := range lines {
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{l.Date.Time, l.SourceNumber, l.Description, l.Billed, l.Paid, l.Balance}})
		bill, paid, closing = bill.Add(l.Billed), paid.Add(l.Paid), l.Balance
	}
	rep.Totals = append(rep.Totals, export.Row{Kind: export.KindTotal, Bold: true, Values: []any{nil, nil, lbl(lang, "Saldo akhir", "Closing balance"), bill, paid, closing}})
	return rep, nil
}
