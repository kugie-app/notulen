package assets

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// AssetDetail is GET /assets/{id}: the asset view with the names the detail
// page shows and whether any depreciation is posted (which locks the
// financial fields).
type AssetDetail struct {
	AssetView
	HasPostedDepreciation  bool   `json:"has_posted_depreciation"`
	CategoryName           string `json:"category_name"`
	ContactName            string `json:"contact_name"`
	AssetAccountName       string `json:"asset_account_name"`
	AccumulatedAccountName string `json:"accumulated_account_name"`
	ExpenseAccountName     string `json:"expense_account_name"`
	CreditAccountName      string `json:"credit_account_name"`
	DisposalAccountName    string `json:"disposal_account_name"`
	DisposalContactName    string `json:"disposal_contact_name"`
}

func detail(ctx context.Context, q dbx.Querier, v AssetView) (AssetDetail, error) {
	d := AssetDetail{AssetView: v}
	acct := `COALESCE((SELECT code || ' ' || name FROM accounts WHERE business_id = a.business_id AND id = a.%s), '')`
	cols := []string{}
	for _, c := range []string{"asset_account_id", "accumulated_account_id", "expense_account_id", "credit_account_id", "disposal_account_id"} {
		cols = append(cols, strings.Replace(acct, "%s", c, 1))
	}
	err := q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM asset_depreciations x WHERE x.asset_id = a.id AND x.reversed_at IS NULL),
		       COALESCE((SELECT name FROM asset_categories WHERE business_id = a.business_id AND id = a.category_id), ''),
		       COALESCE((SELECT name FROM contacts WHERE business_id = a.business_id AND id = a.contact_id), ''),
		       COALESCE((SELECT name FROM contacts WHERE business_id = a.business_id AND id = a.disposal_contact_id), ''),
		       `+strings.Join(cols, ", ")+`
		FROM fixed_assets a WHERE a.business_id = $1 AND a.id = $2`, v.BusinessID, v.ID).
		Scan(&d.HasPostedDepreciation, &d.CategoryName, &d.ContactName, &d.DisposalContactName,
			&d.AssetAccountName, &d.AccumulatedAccountName, &d.ExpenseAccountName, &d.CreditAccountName, &d.DisposalAccountName)
	return d, err
}

// listQuery applies ?q (number, name, location, serial-free text match) and
// paging to the asset list. Without limit, offset or with_counts the plain
// array is returned as before; with any of them the response is
// {rows, total, counts} where counts are per status before the status filter.
func (h *handlers) listResponse(w http.ResponseWriter, r *http.Request, all []AssetView) error {
	qv := r.URL.Query()
	status := qv.Get("status")
	search := strings.ToLower(strings.TrimSpace(qv.Get("q")))
	counts := map[string]int{"all": 0, StatusActive: 0, "disposed": 0, "fully_depreciated": 0}
	rows := []AssetView{}
	for _, a := range all {
		if search != "" && !strings.Contains(strings.ToLower(a.Number+" "+a.Name+" "+a.Location), search) {
			continue
		}
		counts["all"]++
		counts[a.Status]++
		if status != "" && a.Status != status {
			continue
		}
		rows = append(rows, a)
	}
	if !(qv.Has("limit") || qv.Has("offset") || qv.Has("with_counts")) {
		httpjson.OK(w, rows)
		return nil
	}
	total := len(rows)
	limit, offset := 50, 0
	if v, err := strconv.Atoi(qv.Get("limit")); err == nil && v > 0 && v <= 500 {
		limit = v
	}
	if v, err := strconv.Atoi(qv.Get("offset")); err == nil && v >= 0 {
		offset = v
	}
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)
	httpjson.OK(w, map[string]any{"rows": rows[offset:end], "total": total, "counts": counts})
	return nil
}

// CategoryView is an asset category with how many assets use it.
type CategoryView struct {
	sqlc.AssetCategory
	UsageCount int `json:"usage_count"`
}

func categoryViews(ctx context.Context, q dbx.Querier, businessID uuid.UUID, cats []sqlc.AssetCategory) ([]CategoryView, error) {
	rows, err := q.Query(ctx, `SELECT category_id, count(*) FROM fixed_assets WHERE business_id = $1 AND category_id IS NOT NULL GROUP BY category_id`, businessID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	n := map[uuid.UUID]int{}
	for rows.Next() {
		var id uuid.UUID
		var c int
		if err := rows.Scan(&id, &c); err != nil {
			return nil, err
		}
		n[id] = c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]CategoryView, len(cats))
	for i, c := range cats {
		out[i] = CategoryView{AssetCategory: c, UsageCount: n[c.ID]}
	}
	return out, nil
}

// --- exports ---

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

func tr(lang, id, en string) string {
	if lang == "en" {
		return en
	}
	return id
}

func newReport(r *http.Request, kind, title, period, file string) *export.Report {
	b := tenancy.From(r.Context())
	lang := reportLang(r)
	fb := b
	fb.Locale = lang
	return &export.Report{Kind: kind, Title: title, Business: b.Name, Period: period, Lang: lang, Footer: app.Footer(fb),
		FileName: file, GeneratedAt: time.Now().UTC()}
}

// wantsFile reports whether ?format asks for xlsx, csv or pdf.
func wantsFile(r *http.Request) (bool, error) {
	f, err := export.FormatFrom(r)
	return f != export.JSON, err
}

func registerReport(r *http.Request, rep RegisterReport) *export.Report {
	lang := reportLang(r)
	asOf := rep.AsOf.Format(datex.Layout)
	out := newReport(r, "asset_register", tr(lang, "Daftar Aset Tetap", "Fixed Asset Register"), tr(lang, "Per ", "As of ")+asOf,
		tr(lang, "Daftar_Aset_Tetap_", "Fixed_Asset_Register_")+asOf)
	out.Landscape = true
	out.Columns = []export.Column{
		{Key: "number", Label: tr(lang, "Nomor", "Number"), Type: export.Text, Width: 1.4},
		{Key: "name", Label: tr(lang, "Aset", "Asset"), Type: export.Text},
		{Key: "location", Label: tr(lang, "Lokasi", "Location"), Type: export.Text, Width: 1.6},
		{Key: "acquired", Label: tr(lang, "Tgl perolehan", "Acquired"), Type: export.Date},
		{Key: "method", Label: tr(lang, "Metode", "Method"), Type: export.Text, Width: 1.4},
		{Key: "life", Label: tr(lang, "Umur (bln)", "Life (months)"), Type: export.Number, Width: 0.9},
		{Key: "cost", Label: tr(lang, "Harga perolehan", "Cost"), Type: export.Money},
		{Key: "accumulated", Label: tr(lang, "Akumulasi penyusutan", "Accumulated depreciation"), Type: export.Money},
		{Key: "book_value", Label: tr(lang, "Nilai buku", "Book value"), Type: export.Money},
	}
	for _, c := range rep.Categories {
		name := c.Name
		if name == "" {
			name = tr(lang, "Tanpa kategori", "Uncategorised")
		}
		out.Add(export.Row{Kind: export.KindGroup, Bold: true, Values: []any{name, nil, nil, nil, nil, nil, nil, nil, nil}})
		for _, a := range c.Assets {
			out.Add(export.Row{Kind: export.KindLine, Indent: 1, Values: []any{a.Number, a.Name, a.Location, a.AcquisitionDate, a.Method,
				decimalInt(int(a.UsefulLife)), a.Cost, a.Accumulated, a.BookValue}})
		}
		out.Add(export.Row{Kind: export.KindSubtotal, Bold: true, Values: []any{"Subtotal " + name, nil, nil, nil, nil, nil, c.Cost, c.Accumulated, c.BookValue}})
	}
	out.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: []any{"Total", nil, nil, nil, nil, nil, rep.Cost, rep.Accumulated, rep.BookValue}}}
	return out
}

func fiscalReport(r *http.Request, rep FiscalReport) *export.Report {
	lang := reportLang(r)
	period := rep.From.String() + " - " + rep.To.String()
	out := newReport(r, "asset_fiscal", tr(lang, "Koreksi Fiskal Penyusutan", "Depreciation Tax Adjustment"), period,
		tr(lang, "Koreksi_Fiskal_Penyusutan_", "Depreciation_Tax_Adjustment_")+strconv.Itoa(rep.Year))
	out.Landscape = true
	out.Columns = []export.Column{
		{Key: "number", Label: tr(lang, "Nomor", "Number"), Type: export.Text, Width: 1.4},
		{Key: "name", Label: tr(lang, "Aset", "Asset"), Type: export.Text},
		{Key: "acquired", Label: tr(lang, "Tgl perolehan", "Acquired"), Type: export.Date},
		{Key: "group", Label: tr(lang, "Kelompok fiskal", "Tax group"), Type: export.Text, Width: 1.6},
		{Key: "cost", Label: tr(lang, "Harga perolehan", "Cost"), Type: export.Money},
		{Key: "commercial", Label: tr(lang, "Penyusutan komersial", "Book depreciation"), Type: export.Money},
		{Key: "fiscal", Label: tr(lang, "Penyusutan fiskal", "Tax depreciation"), Type: export.Money},
		{Key: "correction", Label: tr(lang, "Koreksi", "Adjustment"), Type: export.Money},
		{Key: "fiscal_book_value", Label: tr(lang, "Nilai sisa fiskal", "Tax book value"), Type: export.Money},
	}
	for _, x := range rep.Rows {
		out.Add(export.Row{Kind: export.KindLine, Values: []any{x.Number, x.Name, x.AcquisitionDate, x.FiscalGroup, x.Cost, x.Commercial, x.Fiscal, x.Correction, x.FiscalBookValue}})
	}
	out.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: []any{"Total", nil, nil, nil, nil, rep.Commercial, rep.Fiscal, rep.Correction, nil}}}
	return out
}

func decimalInt(n int) decimal.Decimal { return decimal.NewFromInt(int64(n)) }
