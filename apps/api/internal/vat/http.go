package vat

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MaxUploadBytes caps the Coretax list files.
const MaxUploadBytes = 10 << 20

func init() {
	app.Register(app.Module{Name: "vat", Mount: Mount})
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "vat_summary", Module: tenancy.ModTax, Action: tenancy.View,
		Description: "Monthly VAT (PPN) worksheet summary for a tax period: output VAT by transaction code, input VAT (creditable and not), returns, the net (kurang bayar / lebih bayar), whether the period is reported, and the number of data issues blocking the Coretax export. Amounts are IDR decimal strings."}, mcpVATSummary))
}

type handlers struct{ d *app.Deps }

// Mount adds /vat/... and /pph/....
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModTax, tenancy.View)
	edit := tenancy.Require(tenancy.ModTax, tenancy.Edit)
	r.Route("/vat", func(r chi.Router) {
		r.With(view).Method("GET", "/periods", httpjson.Handler(h.listPeriods))
		r.With(view).Method("GET", "/periods/{period}", httpjson.Handler(h.worksheet))
		r.With(view).Method("GET", "/periods/{period}/report", httpjson.Handler(h.report))
		r.With(view).Method("GET", "/periods/{period}/coretax.xml", httpjson.Handler(h.coretaxXML))
		r.With(edit).Method("POST", "/periods/{period}/close", httpjson.Handler(h.close))
		r.With(edit).Method("POST", "/periods/{period}/reopen", httpjson.Handler(h.reopen))
		r.With(edit).Method("POST", "/periods/{period}/faktur-numbers", httpjson.Handler(h.importFaktur))
		r.With(view).Method("POST", "/periods/{period}/input-reconciliation", httpjson.Handler(h.reconcile))
	})
	r.Route("/pph", func(r chi.Router) {
		r.Use(view)
		r.Method("GET", "/withholdings", httpjson.Handler(h.withholdings(Withheld)))
		r.Method("GET", "/prepaid", httpjson.Handler(h.withholdings(Prepaid)))
		r.Method("GET", "/bppu.xml", httpjson.Handler(h.bppu))
		r.Method("GET", "/summary", httpjson.Handler(h.pphSummary))
	})
}

func periodParam(r *http.Request) (Period, error) {
	p, ok := ParsePeriod(chi.URLParam(r, "period"))
	if !ok {
		return p, httpjson.Invalid(map[string]string{"period": "invalid_period"})
	}
	return p, nil
}

func (h *handlers) listPeriods(w http.ResponseWriter, r *http.Request) error {
	rows, err := ListPeriods(r.Context(), h.d.Pool)
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

func (h *handlers) worksheet(w http.ResponseWriter, r *http.Request) error {
	p, err := periodParam(r)
	if err != nil {
		return err
	}
	ws, err := Compute(r.Context(), h.d.Pool, p)
	if err != nil {
		return err
	}
	httpjson.OK(w, ws)
	return nil
}

func (h *handlers) close(w http.ResponseWriter, r *http.Request) error {
	return h.periodAction(w, r, Close)
}

func (h *handlers) reopen(w http.ResponseWriter, r *http.Request) error {
	return h.periodAction(w, r, Reopen)
}

func (h *handlers) periodAction(w http.ResponseWriter, r *http.Request, fn func(context.Context, dbx.Querier, Period) (PeriodRow, error)) error {
	p, err := periodParam(r)
	if err != nil {
		return err
	}
	var row PeriodRow
	if err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		row, err = fn(r.Context(), tx, p)
		return err
	}); err != nil {
		return err
	}
	httpjson.OK(w, row)
	return nil
}

func (h *handlers) coretaxXML(w http.ResponseWriter, r *http.Request) error {
	p, err := periodParam(r)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	if v := r.URL.Query().Get("invoice_ids"); v != "" {
		for _, s := range strings.Split(v, ",") {
			id, err := uuid.Parse(strings.TrimSpace(s))
			if err != nil {
				return httpjson.Invalid(map[string]string{"invoice_ids": "invalid"})
			}
			ids = append(ids, id)
		}
	}
	all := r.URL.Query().Get("all") == "1" || r.URL.Query().Get("all") == "true"
	f, err := ExportTaxInvoices(r.Context(), h.d.Pool, p, ids, all)
	if err != nil {
		return err
	}
	writeFile(w, f.Name, f.ContentType, f.Data)
	return nil
}

func writeFile(w http.ResponseWriter, name, ct string, data []byte) {
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, export.SafeFileName(name)))
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func readUpload(w http.ResponseWriter, r *http.Request) (string, []byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxUploadBytes+1<<20)
	file, hdr, err := r.FormFile("file")
	if err != nil {
		return "", nil, httpjson.BadRequest("bad_upload", "send the file as multipart field 'file' (max 10 MB)")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxUploadBytes+1))
	if err != nil {
		return "", nil, httpjson.BadRequest("bad_upload", "could not read the file")
	}
	if len(data) > MaxUploadBytes {
		return "", nil, httpjson.BadRequest("file_too_large", "files are limited to 10 MB")
	}
	return path.Base(hdr.Filename), data, nil
}

func (h *handlers) importFaktur(w http.ResponseWriter, r *http.Request) error {
	if _, err := periodParam(r); err != nil {
		return err
	}
	name, data, err := readUpload(w, r)
	if err != nil {
		return err
	}
	var res *FakturImportResult
	if err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		res, err = ImportFakturNumbers(r.Context(), tx, name, data)
		return err
	}); err != nil {
		return err
	}
	httpjson.OK(w, res)
	return nil
}

func (h *handlers) reconcile(w http.ResponseWriter, r *http.Request) error {
	p, err := periodParam(r)
	if err != nil {
		return err
	}
	name, data, err := readUpload(w, r)
	if err != nil {
		return err
	}
	rows, err := ParseInputList(name, data)
	if err != nil {
		return err
	}
	res, err := Reconcile(r.Context(), h.d.Pool, p, rows)
	if err != nil {
		return err
	}
	httpjson.OK(w, res)
	return nil
}

// ---- reports ----

func reportLang(r *http.Request) string {
	l := r.URL.Query().Get("lang")
	if l == "" {
		l = tenancy.From(r.Context()).Locale
	}
	if l != "en" {
		return "id"
	}
	return l
}

func tr(lang, id, en string) string {
	if lang == "en" {
		return en
	}
	return id
}

func newReport(r *http.Request, kind, title, period, file string, cols []export.Column) *export.Report {
	lang := reportLang(r)
	b := tenancy.From(r.Context())
	fb := b
	fb.Locale = lang
	return &export.Report{Kind: kind, Title: title, Business: b.Name, Period: period, Lang: lang, Footer: app.Footer(fb),
		Columns: cols, FileName: file, GeneratedAt: time.Now().UTC(), Meta: map[string]any{}}
}

func (h *handlers) report(w http.ResponseWriter, r *http.Request) error {
	p, err := periodParam(r)
	if err != nil {
		return err
	}
	ws, err := Compute(r.Context(), h.d.Pool, p)
	if err != nil {
		return err
	}
	l := reportLang(r)
	cols := []export.Column{
		{Key: "description", Label: tr(l, "Keterangan", "Description"), Type: export.Text, Width: 3},
		{Key: "code", Label: tr(l, "Kode", "Code"), Type: export.Text, Width: 0.7},
		{Key: "nsfp", Label: tr(l, "No. faktur pajak", "Tax invoice no."), Type: export.Text, Width: 1.6},
		{Key: "date", Label: tr(l, "Tanggal", "Date"), Type: export.Date},
		{Key: "dpp", Label: "DPP", Type: export.Money},
		{Key: "ppn", Label: "PPN", Type: export.Money},
		{Key: "ppnbm", Label: "PPnBM", Type: export.Money},
	}
	rep := newReport(r, "vat_worksheet", tr(l, "Rekap PPN", "VAT worksheet"), p.String(), "PPN_"+p.String(), cols)
	rep.Landscape = true
	rep.Meta["status"] = ws.Status
	rep.Meta["result"] = ws.Result
	side := func(title string, s Side, docs []Doc, input bool) {
		rep.Add(export.Row{Kind: export.KindSection, Bold: true, Values: []any{title}})
		for _, c := range s.ByCode {
			label := tr(l, "Kode ", "Code ") + c.Code + " " + c.Label
			rep.Add(export.Row{Kind: export.KindGroup, Indent: 1, Values: []any{label, c.Code, nil, nil, c.DPP, c.PPN, c.PPnBM}})
		}
		for _, d := range docs {
			ppn := d.PPN.Mul(decimalSign(d.Sign))
			rep.Add(export.Row{Kind: export.KindLine, Indent: 2, Values: []any{d.Number + " · " + d.ContactName, d.Code, d.NSFP, d.Date.Time,
				d.DPP.Mul(decimalSign(d.Sign)), ppn, d.PPnBM.Mul(decimalSign(d.Sign))}})
		}
		label := tr(l, "PPN keluaran yang harus dipungut sendiri", "Output VAT payable")
		if input {
			label = tr(l, "PPN masukan yang dapat dikreditkan", "Creditable input VAT")
		}
		rep.Add(export.Row{Kind: export.KindSubtotal, Bold: true, Values: []any{label, nil, nil, nil, s.DPP.Sub(s.ReturnDPP), s.NetPPN, s.PPnBM.Sub(s.ReturnPPnBM)}})
	}
	side(tr(l, "Pajak keluaran", "Output VAT"), ws.Output, ws.OutputDocs, false)
	side(tr(l, "Pajak masukan", "Input VAT"), ws.Input, ws.InputDocs, true)
	result := map[string][2]string{"kurang_bayar": {"Kurang bayar", "VAT payable"}, "lebih_bayar": {"Lebih bayar", "VAT overpaid"}, "nihil": {"Nihil", "Nil"}}[ws.Result]
	rep.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: []any{tr(l, result[0], result[1]), nil, nil, nil, nil, ws.NetPPN, nil}}}
	return export.Respond(w, r, rep)
}

func decimalSign(s int) money.D {
	if s < 0 {
		return money.Zero.Sub(oneD)
	}
	return oneD
}

var oneD = money.MustParse("1")

func monthOrRange(r *http.Request) (time.Time, time.Time, error) {
	qv := r.URL.Query()
	if m := qv.Get("month"); m != "" {
		p, ok := ParsePeriod(m)
		if !ok {
			return time.Time{}, time.Time{}, httpjson.Invalid(map[string]string{"month": "invalid_period"})
		}
		return p.Start, p.End(), nil
	}
	today := plans.Today(time.Now())
	from, to := MonthOf(today), today
	for _, f := range []struct {
		key string
		dst *time.Time
	}{{"from", &from}, {"to", &to}} {
		if v := qv.Get(f.key); v != "" {
			t, err := time.Parse("2006-01-02", v)
			if err != nil {
				return from, to, httpjson.Invalid(map[string]string{f.key: "invalid_date"})
			}
			*f.dst = t
		}
	}
	return from, to, nil
}

func (h *handlers) withholdings(fn func(context.Context, dbx.Querier, WithholdingFilter) ([]Withholding, error)) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		from, to, err := monthOrRange(r)
		if err != nil {
			return err
		}
		f := WithholdingFilter{From: from, To: to, Kind: strings.ToUpper(r.URL.Query().Get("kind")), MissingSlip: r.URL.Query().Get("missing_slip") == "1"}
		rows, err := fn(r.Context(), h.d.Pool, f)
		if err != nil {
			return err
		}
		httpjson.OK(w, rows)
		return nil
	}
}

func (h *handlers) bppu(w http.ResponseWriter, r *http.Request) error {
	p, ok := ParsePeriod(r.URL.Query().Get("month"))
	if !ok {
		return httpjson.Invalid(map[string]string{"month": "invalid_period"})
	}
	data, _, err := BPPUXML(r.Context(), h.d.Pool, p)
	if err != nil {
		return err
	}
	writeFile(w, "bppu_"+p.String()+".xml", "application/xml", data)
	return nil
}

// pphSummary is the PPh report by kind and object code: withheld by the
// business, and prepaid (withheld by customers).
func (h *handlers) pphSummary(w http.ResponseWriter, r *http.Request) error {
	from, to, err := monthOrRange(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	f := WithholdingFilter{From: from, To: to, Kind: strings.ToUpper(r.URL.Query().Get("kind"))}
	withheld, err := Withheld(ctx, h.d.Pool, f)
	if err != nil {
		return err
	}
	prepaid, err := Prepaid(ctx, h.d.Pool, f)
	if err != nil {
		return err
	}
	l := reportLang(r)
	cols := []export.Column{
		{Key: "description", Label: tr(l, "Jenis / kode objek pajak", "Kind / tax object code"), Type: export.Text, Width: 3},
		{Key: "count", Label: tr(l, "Jumlah", "Count"), Type: export.Number, Width: 0.6},
		{Key: "base", Label: "DPP", Type: export.Money},
		{Key: "amount", Label: "PPh", Type: export.Money},
	}
	period := from.Format("2006-01-02") + " - " + to.Format("2006-01-02")
	rep := newReport(r, "pph_summary", tr(l, "Rekap PPh", "PPh summary"), period, "PPh_"+from.Format("2006-01-02")+"_"+to.Format("2006-01-02"), cols)
	section := func(title string, list []Withholding) money.D {
		rep.Add(export.Row{Kind: export.KindSection, Bold: true, Values: []any{title}})
		type agg struct {
			name         string
			count        int
			base, amount money.D
		}
		var kinds []string
		byKind := map[string][]string{}
		aggs := map[string]*agg{}
		total := money.Zero
		for _, x := range list {
			key := x.Kind + "|" + x.ObjectCode
			a, ok := aggs[key]
			if !ok {
				if _, seen := byKind[x.Kind]; !seen {
					kinds = append(kinds, x.Kind)
				}
				byKind[x.Kind] = append(byKind[x.Kind], key)
				a = &agg{name: x.ObjectName, base: money.Zero, amount: money.Zero}
				aggs[key] = a
			}
			a.count++
			a.base = a.base.Add(x.Base)
			a.amount = a.amount.Add(x.Amount)
			total = total.Add(x.Amount)
		}
		for _, k := range kinds {
			kb, ka, kc := money.Zero, money.Zero, 0
			for _, key := range byKind[k] {
				a := aggs[key]
				code := strings.TrimPrefix(key, k+"|")
				label := code
				if label == "" {
					label = tr(l, "(tanpa kode objek)", "(no object code)")
				}
				if a.name != "" {
					label += " " + a.name
				}
				rep.Add(export.Row{Kind: export.KindLine, Indent: 2, Values: []any{label, a.count, a.base, a.amount}})
				kb, ka, kc = kb.Add(a.base), ka.Add(a.amount), kc+a.count
			}
			rep.Add(export.Row{Kind: export.KindSubtotal, Indent: 1, Bold: true, Values: []any{kindLabel(k), kc, kb, ka}})
		}
		return total
	}
	tw := section(tr(l, "PPh yang dipotong/dipungut", "PPh withheld by us"), withheld)
	tp := section(tr(l, "PPh dipotong pihak lain (kredit pajak)", "PPh withheld by customers (tax credit)"), prepaid)
	rep.Totals = []export.Row{
		{Kind: export.KindTotal, Bold: true, Values: []any{tr(l, "Total dipotong", "Total withheld"), nil, nil, tw}},
		{Kind: export.KindTotal, Bold: true, Values: []any{tr(l, "Total kredit pajak", "Total tax credits"), nil, nil, tp}},
	}
	return export.Respond(w, r, rep)
}

func kindLabel(k string) string {
	switch k {
	case "PPH4_2":
		return "PPh 4(2)"
	case "PPH15", "PPH21", "PPH22", "PPH23", "PPH26":
		return "PPh " + strings.TrimPrefix(k, "PPH")
	}
	return k
}

// ---- MCP ----

type mcpPeriodIn struct {
	Period string `json:"period,omitempty" jsonschema:"Tax period YYYY-MM; default last month"`
}

func mcpVATSummary(ctx context.Context, d *app.Deps, in mcpPeriodIn) (map[string]any, error) {
	if in.Period == "" {
		in.Period = MonthOf(plans.Today(time.Now())).AddDate(0, -1, 0).Format("2006-01")
	}
	p, ok := ParsePeriod(in.Period)
	if !ok {
		return nil, httpjson.Invalid(map[string]string{"period": "invalid_period"})
	}
	ws, err := Compute(ctx, d.Pool, p)
	if err != nil {
		return nil, err
	}
	errs, warns := 0, 0
	for _, i := range ws.Issues {
		if i.Severity == "error" {
			errs++
		} else {
			warns++
		}
	}
	return map[string]any{"period": ws.Period, "status": ws.Status, "number": ws.Number, "output": ws.Output, "input": ws.Input,
		"net_ppn": ws.NetPPN, "result": ws.Result, "output_documents": len(ws.OutputDocs), "input_documents": len(ws.InputDocs),
		"issues": errs, "warnings": warns}, nil
}
