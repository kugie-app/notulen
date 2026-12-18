package sales

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/contacts"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// PayingClients counts distinct customers with a payment on an invoice
// since a time (plans.SetPayingClients): the daily customer email cap.
func PayingClients(ctx context.Context, q dbx.Querier, businessID uuid.UUID, since time.Time) (int, error) {
	var n int
	err := q.QueryRow(ctx, `
		SELECT count(DISTINCT i.contact_id) FROM sales_invoice_credits ic JOIN sales_invoices i ON i.id = ic.invoice_id
		WHERE ic.business_id = $1 AND ic.source_type = 'sales_payment' AND ic.date >= $2::date AND i.state = 'posted'`, businessID, since).Scan(&n)
	return n, err
}

// AgeingBuckets are the AR ageing columns.
var AgeingBuckets = []string{"current", "1_30", "31_60", "61_90", "over_90"}

func bucketOf(daysOverdue int) int {
	switch {
	case daysOverdue <= 0:
		return 0
	case daysOverdue <= 30:
		return 1
	case daysOverdue <= 60:
		return 2
	case daysOverdue <= 90:
		return 3
	}
	return 4
}

// AgeingInvoice is one open invoice as of a date.
type AgeingInvoice struct {
	InvoiceID   uuid.UUID  `json:"invoice_id"`
	Number      string     `json:"number"`
	Date        datex.Date `json:"date"`
	DueDate     datex.Date `json:"due_date"`
	ContactID   uuid.UUID  `json:"contact_id"`
	ContactName string     `json:"contact_name"`
	Total       money.D    `json:"total"`
	Balance     money.D    `json:"balance"`
	DaysOverdue int        `json:"days_overdue"`
	Bucket      string     `json:"bucket"`
}

// AgeingRow is one customer's open receivable by bucket.
type AgeingRow struct {
	ContactID   uuid.UUID `json:"contact_id"`
	ContactName string    `json:"contact_name"`
	Buckets     []money.D `json:"buckets"` // in AgeingBuckets order
	Total       money.D   `json:"total"`
}

// OpenInvoices lists invoices with a balance as of asOf (payments, applied
// down payments and returns dated after asOf are ignored).
func OpenInvoices(ctx context.Context, q dbx.Querier, asOf time.Time, contactID *uuid.UUID) ([]AgeingInvoice, error) {
	args := []any{tenancy.From(ctx).ID, asOf}
	where := ""
	if contactID != nil {
		args = append(args, *contactID)
		where = " AND h.contact_id = $3"
	}
	rows, err := q.Query(ctx, `
		SELECT h.id, h.number, h.date, h.due_date, h.contact_id, c.name, h.total,
		       h.total - COALESCE((SELECT sum(amount) FROM sales_invoice_credits ic WHERE ic.invoice_id = h.id AND ic.date <= $2::date), 0)
		FROM sales_invoices h JOIN contacts c ON c.id = h.contact_id
		WHERE h.business_id = $1 AND h.state = 'posted' AND h.date <= $2::date`+where+`
		ORDER BY c.name, h.due_date, h.number`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgeingInvoice{}
	for rows.Next() {
		var x AgeingInvoice
		if err := rows.Scan(&x.InvoiceID, &x.Number, &x.Date.Time, &x.DueDate.Time, &x.ContactID, &x.ContactName, &x.Total, &x.Balance); err != nil {
			return nil, err
		}
		if !x.Balance.IsPositive() {
			continue
		}
		x.DaysOverdue = int(asOf.Sub(x.DueDate.Time).Hours() / 24)
		x.Bucket = AgeingBuckets[bucketOf(x.DaysOverdue)]
		out = append(out, x)
	}
	return out, rows.Err()
}

// ARAgeing summarises open invoices by customer and bucket as of asOf.
func ARAgeing(ctx context.Context, q dbx.Querier, asOf time.Time) ([]AgeingRow, AgeingRow, error) {
	inv, err := OpenInvoices(ctx, q, asOf, nil)
	if err != nil {
		return nil, AgeingRow{}, err
	}
	zero := func() []money.D { return []money.D{money.Zero, money.Zero, money.Zero, money.Zero, money.Zero} }
	byContact := map[uuid.UUID]*AgeingRow{}
	var order []uuid.UUID
	total := AgeingRow{ContactName: "Total", Buckets: zero(), Total: money.Zero}
	for _, x := range inv {
		r, ok := byContact[x.ContactID]
		if !ok {
			r = &AgeingRow{ContactID: x.ContactID, ContactName: x.ContactName, Buckets: zero(), Total: money.Zero}
			byContact[x.ContactID] = r
			order = append(order, x.ContactID)
		}
		i := bucketOf(x.DaysOverdue)
		r.Buckets[i] = r.Buckets[i].Add(x.Balance)
		r.Total = r.Total.Add(x.Balance)
		total.Buckets[i] = total.Buckets[i].Add(x.Balance)
		total.Total = total.Total.Add(x.Balance)
	}
	out := make([]AgeingRow, 0, len(order))
	for _, id := range order {
		out = append(out, *byContact[id])
	}
	return out, total, nil
}

// ---- report plumbing ----

var reportLabels = map[string][2]string{
	"ar_ageing":          {"Umur Piutang", "AR Ageing"},
	"ar_ageing_detail":   {"Rincian Umur Piutang", "AR Ageing Detail"},
	"sales_by_customer":  {"Penjualan per Pelanggan", "Sales by Customer"},
	"sales_by_item":      {"Penjualan per Barang", "Sales by Item"},
	"sales_invoices":     {"Daftar Faktur Penjualan dan Pajak", "Sales Invoices with Tax"},
	"customer_payments":  {"Penerimaan Pelanggan", "Customer Payments"},
	"customer_statement": {"Laporan Rekening Pelanggan", "Customer Statement"},
	"customer":           {"Pelanggan", "Customer"},
	"current":            {"Belum jatuh tempo", "Current"},
	"1_30":               {"1-30 hari", "1-30 days"},
	"31_60":              {"31-60 hari", "31-60 days"},
	"61_90":              {"61-90 hari", "61-90 days"},
	"over_90":            {"> 90 hari", "> 90 days"},
	"total":              {"Total", "Total"},
	"number":             {"Nomor", "Number"},
	"date":               {"Tanggal", "Date"},
	"due_date":           {"Jatuh tempo", "Due date"},
	"days":               {"Hari lewat", "Days overdue"},
	"balance":            {"Sisa", "Balance"},
	"invoices":           {"Faktur", "Invoices"},
	"sales":              {"Penjualan (DPP)", "Sales (tax base)"},
	"returns":            {"Retur", "Returns"},
	"net_sales":          {"Penjualan bersih", "Net sales"},
	"item":               {"Barang/jasa", "Item"},
	"qty":                {"Kuantitas", "Qty"},
	"cogs":               {"HPP", "COGS"},
	"gross_profit":       {"Laba kotor", "Gross profit"},
	"npwp":               {"NPWP/NIK", "Tax ID"},
	"faktur":             {"No. faktur pajak", "Tax invoice no."},
	"code":               {"Kode", "Code"},
	"other_dpp":          {"DPP nilai lain", "Other tax base"},
	"status":             {"Status", "Status"},
	"method":             {"Metode", "Method"},
	"received":           {"Diterima", "Received"},
	"withholding":        {"PPh dipotong", "PPh withheld"},
	"bank_charges":       {"Biaya bank", "Bank charges"},
	"applied":            {"Dilunasi", "Applied"},
	"overpayment":        {"Lebih bayar", "Overpayment"},
	"description":        {"Keterangan", "Description"},
	"charges":            {"Tagihan", "Charges"},
	"payments":           {"Pembayaran", "Payments"},
	"opening":            {"Saldo awal", "Opening balance"},
	"closing":            {"Saldo akhir", "Closing balance"},
	"as_of":              {"Per", "As of"},
}

func lbl(lang, key string) string {
	l, ok := reportLabels[key]
	if !ok {
		return key
	}
	if lang == "en" {
		return l[1]
	}
	return l[0]
}

func reportLang(r *http.Request) string {
	l := r.URL.Query().Get("lang")
	if l == "" {
		l = tenancy.From(r.Context()).Locale
	}
	if l != "en" {
		l = "id"
	}
	return l
}

func newReport(r *http.Request, kind, period, suffix string) *export.Report {
	lang := reportLang(r)
	b := tenancy.From(r.Context())
	fb := b
	fb.Locale = lang
	title := lbl(lang, kind)
	return &export.Report{Kind: kind, Title: title, Business: b.Name, Period: period, Lang: lang, Footer: app.Footer(fb),
		FileName: strings.ReplaceAll(title, " ", "_") + "_" + suffix, GeneratedAt: time.Now().UTC(), Meta: map[string]any{}}
}

func dateParam(r *http.Request, key string, def time.Time) (time.Time, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return t, httpjson.Invalid(map[string]string{key: "invalid_date"})
	}
	return t, nil
}

func rangeParams(r *http.Request) (time.Time, time.Time, error) {
	t := today()
	from, err := dateParam(r, "from", time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return from, t, err
	}
	to, err := dateParam(r, "to", t)
	return from, to, err
}

func period(lang string, from, to time.Time) string {
	return fmtDate(from, lang) + " - " + fmtDate(to, lang)
}

func col(lang, key string, t export.ColType) export.Column {
	return export.Column{Key: key, Label: lbl(lang, key), Type: t}
}

// ---- reports ----

func (h *handlers) ageingSummary(w http.ResponseWriter, r *http.Request) error {
	asOf, err := dateParam(r, "as_of", today())
	if err != nil {
		return err
	}
	rows, total, err := ARAgeing(r.Context(), h.d.Pool, asOf)
	if err != nil {
		return err
	}
	rep := newReport(r, "ar_ageing", "", asOf.Format("2006-01-02"))
	rep.Period = lbl(rep.Lang, "as_of") + " " + fmtDate(asOf, rep.Lang)
	rep.Columns = []export.Column{col(rep.Lang, "customer", export.Text)}
	for _, b := range AgeingBuckets {
		rep.Columns = append(rep.Columns, col(rep.Lang, b, export.Money))
	}
	rep.Columns = append(rep.Columns, col(rep.Lang, "total", export.Money))
	row := func(a AgeingRow, kind string) export.Row {
		v := []any{a.ContactName}
		for _, b := range a.Buckets {
			v = append(v, b)
		}
		return export.Row{Kind: kind, Values: append(v, a.Total)}
	}
	for _, a := range rows {
		rep.Add(row(a, export.KindLine))
	}
	total.ContactName = lbl(rep.Lang, "total")
	rep.Totals = []export.Row{row(total, export.KindTotal)}
	rep.Landscape = true
	return export.Respond(w, r, rep)
}

func (h *handlers) ageingDetail(w http.ResponseWriter, r *http.Request) error {
	asOf, err := dateParam(r, "as_of", today())
	if err != nil {
		return err
	}
	var cid *uuid.UUID
	if v := r.URL.Query().Get("contact_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return httpjson.Invalid(map[string]string{"contact_id": "invalid"})
		}
		cid = &id
	}
	inv, err := OpenInvoices(r.Context(), h.d.Pool, asOf, cid)
	if err != nil {
		return err
	}
	rep := newReport(r, "ar_ageing_detail", "", asOf.Format("2006-01-02"))
	l := rep.Lang
	rep.Period = lbl(l, "as_of") + " " + fmtDate(asOf, l)
	rep.Columns = []export.Column{col(l, "customer", export.Text), col(l, "number", export.Text), col(l, "date", export.Date), col(l, "due_date", export.Date),
		col(l, "days", export.Number), col(l, "status", export.Text), col(l, "total", export.Money), col(l, "balance", export.Money)}
	sum := money.Zero
	for _, x := range inv {
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{x.ContactName, x.Number, x.Date, x.DueDate, money.D(decimalInt(x.DaysOverdue)), lbl(l, x.Bucket), x.Total, x.Balance}})
		sum = sum.Add(x.Balance)
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Values: []any{lbl(l, "total"), nil, nil, nil, nil, nil, nil, sum}}}
	return export.Respond(w, r, rep)
}

func decimalInt(n int) money.D { return decimal.NewFromInt(int64(n)) }

func (h *handlers) salesByCustomer(w http.ResponseWriter, r *http.Request) error {
	from, to, err := rangeParams(r)
	if err != nil {
		return err
	}
	rows, err := h.d.Pool.Query(r.Context(), `
		WITH inv AS (
			SELECT contact_id, count(*) n, sum(dpp) dpp, sum(ppn) ppn, sum(total) total FROM sales_invoices
			WHERE business_id = $1 AND state = 'posted' AND date BETWEEN $2 AND $3 GROUP BY contact_id),
		ret AS (
			SELECT contact_id, sum(dpp) dpp FROM sales_returns WHERE business_id = $1 AND state = 'posted' AND date BETWEEN $2 AND $3 GROUP BY contact_id)
		SELECT c.name, COALESCE(inv.n, 0), COALESCE(inv.dpp, 0), COALESCE(inv.ppn, 0), COALESCE(inv.total, 0), COALESCE(ret.dpp, 0)
		FROM contacts c LEFT JOIN inv ON inv.contact_id = c.id LEFT JOIN ret ON ret.contact_id = c.id
		WHERE c.business_id = $1 AND (inv.contact_id IS NOT NULL OR ret.contact_id IS NOT NULL)
		ORDER BY COALESCE(inv.dpp, 0) DESC, c.name`, tenancy.From(r.Context()).ID, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	rep := newReport(r, "sales_by_customer", "", from.Format("2006-01-02")+"_"+to.Format("2006-01-02"))
	l := rep.Lang
	rep.Period = period(l, from, to)
	rep.Columns = []export.Column{col(l, "customer", export.Text), col(l, "invoices", export.Number), col(l, "sales", export.Money), {Key: "ppn", Label: "PPN", Type: export.Money},
		col(l, "total", export.Money), col(l, "returns", export.Money), col(l, "net_sales", export.Money)}
	tot := make([]money.D, 6)
	for i := range tot {
		tot[i] = money.Zero
	}
	for rows.Next() {
		var name string
		var n int
		var dpp, ppn, total, ret money.D
		if err := rows.Scan(&name, &n, &dpp, &ppn, &total, &ret); err != nil {
			return err
		}
		net := dpp.Sub(ret)
		vals := []money.D{decimalInt(n), dpp, ppn, total, ret, net}
		for i, v := range vals {
			tot[i] = tot[i].Add(v)
		}
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{name, vals[0], dpp, ppn, total, ret, net}})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Values: []any{lbl(l, "total"), tot[0], tot[1], tot[2], tot[3], tot[4], tot[5]}}}
	return export.Respond(w, r, rep)
}

func (h *handlers) salesByItem(w http.ResponseWriter, r *http.Request) error {
	from, to, err := rangeParams(r)
	if err != nil {
		return err
	}
	// Cost of a line invoiced from a delivery is the delivery line's cost,
	// prorated by quantity.
	rows, err := h.d.Pool.Query(r.Context(), `
		SELECT COALESCE(it.code, ''), COALESCE(it.name, l.description), sum(l.base_qty), sum(l.dpp),
		       sum(CASE WHEN l.delivery_line_id IS NULL THEN l.cost
		                ELSE COALESCE((SELECT CASE WHEN dl.qty > 0 THEN round(dl.cost * l.qty / dl.qty, 2) ELSE 0 END FROM delivery_lines dl WHERE dl.id = l.delivery_line_id), 0) END)
		FROM sales_invoice_lines l JOIN sales_invoices h ON h.id = l.doc_id LEFT JOIN items it ON it.id = l.item_id
		WHERE h.business_id = $1 AND h.state = 'posted' AND h.date BETWEEN $2 AND $3
		GROUP BY 1, 2 ORDER BY 4 DESC`, tenancy.From(r.Context()).ID, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	rep := newReport(r, "sales_by_item", "", from.Format("2006-01-02")+"_"+to.Format("2006-01-02"))
	l := rep.Lang
	rep.Period = period(l, from, to)
	rep.Columns = []export.Column{col(l, "code", export.Text), col(l, "item", export.Text), col(l, "qty", export.Number), col(l, "sales", export.Money),
		col(l, "cogs", export.Money), col(l, "gross_profit", export.Money)}
	ts, tc := money.Zero, money.Zero
	for rows.Next() {
		var code, name string
		var qty, sales, cost money.D
		if err := rows.Scan(&code, &name, &qty, &sales, &cost); err != nil {
			return err
		}
		ts, tc = ts.Add(sales), tc.Add(cost)
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{code, name, qty, sales, cost, sales.Sub(cost)}})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Values: []any{lbl(l, "total"), nil, nil, ts, tc, ts.Sub(tc)}}}
	return export.Respond(w, r, rep)
}

func (h *handlers) invoiceTaxList(w http.ResponseWriter, r *http.Request) error {
	from, to, err := rangeParams(r)
	if err != nil {
		return err
	}
	rows, err := h.d.Pool.Query(r.Context(), `
		SELECT h.number, h.date, c.name, h.buyer_tax_id_number, h.faktur_number, h.transaction_code, h.dpp, h.other_dpp, h.ppn, h.ppnbm, h.total, (`+statusExpr+`)
		FROM sales_invoices h JOIN contacts c ON c.id = h.contact_id
		WHERE h.business_id = $1 AND h.state <> 'draft' AND h.date BETWEEN $2 AND $3 ORDER BY h.date, h.number`, tenancy.From(r.Context()).ID, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	rep := newReport(r, "sales_invoices", "", from.Format("2006-01-02")+"_"+to.Format("2006-01-02"))
	l := rep.Lang
	rep.Period = period(l, from, to)
	rep.Landscape = true
	rep.Columns = []export.Column{col(l, "number", export.Text), col(l, "date", export.Date), col(l, "customer", export.Text), col(l, "npwp", export.Text),
		col(l, "faktur", export.Text), {Key: "code", Label: lbl(l, "code"), Type: export.Text, Width: 0.8}, {Key: "dpp", Label: "DPP", Type: export.Money}, col(l, "other_dpp", export.Money),
		{Key: "ppn", Label: "PPN", Type: export.Money}, {Key: "ppnbm", Label: "PPnBM", Type: export.Money}, col(l, "total", export.Money), col(l, "status", export.Text)}
	sums := []money.D{money.Zero, money.Zero, money.Zero, money.Zero, money.Zero}
	for rows.Next() {
		var number, name, npwp, faktur, code, status string
		var date time.Time
		var dpp, other, ppn, ppnbm, total money.D
		if err := rows.Scan(&number, &date, &name, &npwp, &faktur, &code, &dpp, &other, &ppn, &ppnbm, &total, &status); err != nil {
			return err
		}
		if status != "void" {
			for i, v := range []money.D{dpp, other, ppn, ppnbm, total} {
				sums[i] = sums[i].Add(v)
			}
		}
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{number, date, name, npwp, faktur, code, dpp, other, ppn, ppnbm, total, status}})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Values: []any{lbl(l, "total"), nil, nil, nil, nil, nil, sums[0], sums[1], sums[2], sums[3], sums[4], nil}}}
	return export.Respond(w, r, rep)
}

func (h *handlers) paymentList(w http.ResponseWriter, r *http.Request) error {
	from, to, err := rangeParams(r)
	if err != nil {
		return err
	}
	rows, err := h.d.Pool.Query(r.Context(), `
		SELECT p.number, p.date, c.name, p.payment_method, a.name, p.amount, p.withholding, p.bank_charges, p.applied, p.overpayment
		FROM sales_payments p JOIN contacts c ON c.id = p.contact_id JOIN accounts a ON a.id = p.account_id
		WHERE p.business_id = $1 AND p.state = 'posted' AND p.date BETWEEN $2 AND $3 ORDER BY p.date, p.number`, tenancy.From(r.Context()).ID, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	rep := newReport(r, "customer_payments", "", from.Format("2006-01-02")+"_"+to.Format("2006-01-02"))
	l := rep.Lang
	rep.Period = period(l, from, to)
	rep.Landscape = true
	rep.Columns = []export.Column{col(l, "number", export.Text), col(l, "date", export.Date), col(l, "customer", export.Text), col(l, "method", export.Text),
		{Key: "account", Label: tr(l, "Akun", "Account"), Type: export.Text}, col(l, "received", export.Money), col(l, "withholding", export.Money),
		col(l, "bank_charges", export.Money), col(l, "applied", export.Money), col(l, "overpayment", export.Money)}
	sums := []money.D{money.Zero, money.Zero, money.Zero, money.Zero, money.Zero}
	for rows.Next() {
		var number, name, method, acct string
		var date time.Time
		v := make([]money.D, 5)
		if err := rows.Scan(&number, &date, &name, &method, &acct, &v[0], &v[1], &v[2], &v[3], &v[4]); err != nil {
			return err
		}
		for i := range v {
			sums[i] = sums[i].Add(v[i])
		}
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{number, date, name, method, acct, v[0], v[1], v[2], v[3], v[4]}})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Values: []any{lbl(l, "total"), nil, nil, nil, nil, sums[0], sums[1], sums[2], sums[3], sums[4]}}}
	return export.Respond(w, r, rep)
}

// StatementLine is one movement on a customer's receivable.
type StatementLine struct {
	Date        time.Time
	Number      string
	Description string
	Debit       money.D
	Credit      money.D
}

// CustomerStatement returns the opening receivable before from and the
// movements from..to, from the ledger (receivable accounts tagged with the
// contact).
func CustomerStatement(ctx context.Context, q dbx.Querier, contactID uuid.UUID, from, to time.Time) (money.D, []StatementLine, error) {
	b := tenancy.From(ctx)
	var opening money.D
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(l.debit - l.credit), 0) FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		JOIN accounts a ON a.id = l.account_id WHERE l.business_id = $1 AND l.contact_id = $2 AND a.category = 'receivable' AND e.date < $3`,
		b.ID, contactID, from).Scan(&opening); err != nil {
		return opening, nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT e.date, e.source_type, e.source_number, e.number, e.reversal_of IS NOT NULL, sum(l.debit), sum(l.credit)
		FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 AND l.contact_id = $2 AND a.category = 'receivable' AND e.date BETWEEN $3 AND $4
		GROUP BY e.id, e.date, e.source_type, e.source_number, e.number, e.reversal_of, e.created_at
		ORDER BY e.date, e.created_at`, b.ID, contactID, from, to)
	if err != nil {
		return opening, nil, err
	}
	defer rows.Close()
	var out []StatementLine
	lang := b.Locale
	for rows.Next() {
		var s StatementLine
		var src, srcNo, jno string
		var reversal bool
		if err := rows.Scan(&s.Date, &src, &srcNo, &jno, &reversal, &s.Debit, &s.Credit); err != nil {
			return opening, nil, err
		}
		s.Number = srcNo
		if s.Number == "" {
			s.Number = jno
		}
		s.Description = sourceLabel(src, lang)
		if reversal {
			s.Description += tr(lang, " (dibatalkan)", " (reversed)")
		}
		out = append(out, s)
	}
	return opening, out, rows.Err()
}

func sourceLabel(src, lang string) string {
	m := map[string][2]string{
		SourceInvoice: {"Faktur", "Invoice"}, SourcePayment: {"Pembayaran", "Payment"}, SourceApplication: {"Pemakaian uang muka", "Down payment applied"},
		SourceReturn: {"Retur", "Return"}, "opening_balance": {"Saldo awal", "Opening balance"}, "manual": {"Jurnal umum", "Journal"},
	}
	if v, ok := m[src]; ok {
		return tr(lang, v[0], v[1])
	}
	return src
}

func (h *handlers) statement(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := contacts.Get(ctx, h.d.Pool, tenancy.From(ctx).ID, id)
	if err != nil {
		return err
	}
	from, to, err := rangeParams(r)
	if err != nil {
		return err
	}
	opening, lines, err := CustomerStatement(ctx, h.d.Pool, id, from, to)
	if err != nil {
		return err
	}
	rep := newReport(r, "customer_statement", "", export.SafeFileName(c.Name)+"_"+to.Format("2006-01-02"))
	l := rep.Lang
	rep.Period = period(l, from, to)
	rep.Subtitle = c.Name + " · " + rep.Period
	rep.Title = lbl(l, "customer_statement") + " · " + c.Name
	rep.Columns = []export.Column{col(l, "date", export.Date), col(l, "number", export.Text), col(l, "description", export.Text),
		col(l, "charges", export.Money), col(l, "payments", export.Money), col(l, "balance", export.Money)}
	bal := opening
	rep.Add(export.Row{Kind: export.KindSubtotal, Values: []any{from, nil, lbl(l, "opening"), nil, nil, opening}})
	td, tc := money.Zero, money.Zero
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Date.Before(lines[j].Date) })
	for _, s := range lines {
		bal = bal.Add(s.Debit).Sub(s.Credit)
		td, tc = td.Add(s.Debit), tc.Add(s.Credit)
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{s.Date, s.Number, s.Description, s.Debit, s.Credit, bal}})
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Values: []any{to, nil, lbl(l, "closing"), td, tc, bal}}}
	rep.Meta["contact_id"] = id
	rep.Meta["opening"] = opening.StringFixed(2)
	rep.Meta["closing"] = bal.StringFixed(2)
	return export.Respond(w, r, rep)
}
