package reports

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
)

// maxColumns caps comparison and monthly columns.
const maxColumns = 24

// block appends a category heading, its accounts and a subtotal at indent,
// and returns the subtotal per column. values gives an account's amounts.
func (e *env) block(rep *export.Report, indent int, title, totalTitle string, cats []string, n int, showZero bool, values func(id uuid.UUID, cat string) []decimal.Decimal) []decimal.Decimal {
	total := zeros(n)
	var rows []export.Row
	for _, a := range e.accountsIn(cats...) {
		v := values(a.ID, a.Category)
		if allZero(v) && (!showZero || a.IsHeader || a.IsArchived) {
			continue
		}
		addInto(total, v)
		ai := indent + 1
		if title == "" {
			ai = indent
		}
		rows = append(rows, export.Row{Kind: export.KindAccount, Indent: ai, AccountID: idPtr(a.ID), Values: vals(e.accountLabel(a), v)})
	}
	if len(rows) == 0 {
		return total
	}
	if title == "" {
		// No heading level: the caller's heading already names the accounts.
		rep.Rows = append(rep.Rows, rows...)
		return total
	}
	rep.Add(heading(export.KindGroup, indent, title, n))
	rep.Rows = append(rep.Rows, rows...)
	rep.Add(export.Row{Kind: export.KindSubtotal, Indent: indent, Bold: true, Values: vals(totalTitle, total)})
	return total
}

// padNil fills a heading row with blank cells.
func padNil(r *export.Row, n int) {
	for len(r.Values) < n+1 {
		r.Values = append(r.Values, nil)
	}
}

func heading(kind string, indent int, title string, n int) export.Row {
	r := export.Row{Kind: kind, Indent: indent, Bold: true, Values: []any{title}}
	padNil(&r, n)
	return r
}

// ---- balance sheet ----

// BalanceSheetOptions configures BalanceSheet.
type BalanceSheetOptions struct {
	AsOf    time.Time
	Compare Compare
	// From is the first month for monthly columns (default: fiscal year start).
	From     *time.Time
	ShowZero bool
	Lang     string
}

// bsSections groups the 17 categories into balance sheet sections.
var bsSections = []struct {
	key  string
	cats []string
}{
	{"current_assets", []string{"cash_bank", "receivable", "inventory", "other_current_asset"}},
	{"fixed_assets", []string{"fixed_asset", "depreciation"}},
	{"other_assets", []string{"other_asset"}},
	{"current_liabilities", []string{"payable", "credit_card", "other_current_liability"}},
	{"long_term_liabilities", []string{"long_term_liability"}},
}

// bsDates returns the as-of date of each column.
func (e *env) bsDates(o BalanceSheetOptions) []time.Time {
	dates := []time.Time{o.AsOf}
	switch {
	case o.Compare.Monthly:
		from := e.fiscalStart(o.AsOf)
		if o.From != nil {
			from = *o.From
		}
		dates = nil
		for d := monthEnd(from); d.Before(o.AsOf) && len(dates) < maxColumns-1; d = monthEnd(d.AddDate(0, 0, 1)) {
			dates = append(dates, d)
		}
		dates = append(dates, o.AsOf)
	case o.Compare.Mode == "previous_period":
		for i := 1; i <= o.Compare.Count; i++ {
			dates = append(dates, addMonths(o.AsOf, -i))
		}
	case o.Compare.Mode == "previous_year":
		for i := 1; i <= o.Compare.Count; i++ {
			dates = append(dates, addMonths(o.AsOf, -12*i))
		}
	}
	return dates
}

// BalanceSheet builds the balance sheet (neraca) as of one or more dates.
// Equity shows the equity accounts plus two computed lines: earnings of
// earlier fiscal years that were never closed, and current year earnings
// (profit from the fiscal year start to the as-of date). Meta "balanced"
// reports whether total assets equal total liabilities and equity in every
// column.
func BalanceSheet(ctx context.Context, q dbx.Querier, o BalanceSheetOptions) (*export.Report, error) {
	e, err := loadEnv(ctx, q, o.Lang)
	if err != nil {
		return nil, err
	}
	dates := e.bsDates(o)
	n := len(dates)
	spans := make([]Span, 0, 2*n)
	for _, d := range dates {
		spans = append(spans, Span{To: d}, Span{To: e.fiscalStart(d).AddDate(0, 0, -1)})
	}
	maps, err := netByAccount(ctx, q, e.biz.ID, spans, false)
	if err != nil {
		return nil, err
	}
	at := func(id uuid.UUID, cat string) []decimal.Decimal {
		out := make([]decimal.Decimal, n)
		for i := range dates {
			out[i] = natural(cat, maps[2*i][id])
		}
		return out
	}

	rep := e.newReport("balance_sheet", asOfPeriod(e.lang, o.AsOf), o.AsOf.Format("2006-01-02"))
	rep.Columns = []export.Column{{Key: "account", Label: e.t("col_account"), Type: export.Text}}
	for i, d := range dates {
		rep.Columns = append(rep.Columns, export.Column{Key: colKey(i), Label: shortDate(e.lang, d), Type: export.Money})
	}

	sectionTotals := map[string][]decimal.Decimal{}
	emit := func(key string, cats []string) {
		head := len(rep.Rows)
		rep.Add(heading(export.KindGroup, 1, e.t(key), n))
		total := zeros(n)
		for _, c := range cats {
			if len(cats) == 1 {
				// A one-category section lists its accounts directly.
				addInto(total, e.block(rep, 2, "", "", cats, n, o.ShowZero, at))
				continue
			}
			lbl := e.t("cat_" + c)
			if c == "fixed_asset" {
				lbl = e.t("fixed_assets_cost")
			}
			addInto(total, e.block(rep, 2, lbl, e.t("total_prefix")+" "+lower(lbl), []string{c}, n, o.ShowZero, at))
		}
		sectionTotals[key] = total
		if len(rep.Rows) == head+1 && !o.ShowZero && key != "current_assets" && key != "current_liabilities" {
			// Empty optional section (e.g. no other assets): leave it out.
			rep.Rows = rep.Rows[:head]
			return
		}
		rep.Add(export.Row{Kind: export.KindSubtotal, Indent: 1, Bold: true, Values: vals(e.t("total_prefix")+" "+lower(e.t(key)), total)})
	}

	rep.Add(heading(export.KindSection, 0, e.t("assets"), n))
	for _, s := range bsSections[:3] {
		emit(s.key, s.cats)
	}
	totalAssets := zeros(n)
	for _, k := range []string{"current_assets", "fixed_assets", "other_assets"} {
		addInto(totalAssets, sectionTotals[k])
	}
	rep.Add(export.Row{Kind: export.KindTotal, Bold: true, Values: vals(e.t("total_assets"), totalAssets)})

	rep.Add(heading(export.KindSection, 0, e.t("liabilities_equity"), n))
	for _, s := range bsSections[3:] {
		emit(s.key, s.cats)
	}
	totalLiab := zeros(n)
	addInto(totalLiab, sectionTotals["current_liabilities"])
	addInto(totalLiab, sectionTotals["long_term_liabilities"])
	rep.Add(export.Row{Kind: export.KindSubtotal, Indent: 1, Bold: true, Values: vals(e.t("total_liabilities"), totalLiab)})

	// Equity.
	rep.Add(heading(export.KindGroup, 1, e.t("equity"), n))
	totalEq := zeros(n)
	for _, a := range e.accountsIn("equity") {
		v := at(a.ID, a.Category)
		if allZero(v) && (!o.ShowZero || a.IsHeader || a.IsArchived) {
			continue
		}
		addInto(totalEq, v)
		rep.Add(export.Row{Kind: export.KindAccount, Indent: 2, AccountID: idPtr(a.ID), Values: vals(e.accountLabel(a), v)})
	}
	prior, cyp := zeros(n), zeros(n)
	for i := range dates {
		prior[i] = e.netProfit(maps[2*i+1])
		cyp[i] = e.netProfit(maps[2*i]).Sub(prior[i])
	}
	if !allZero(prior) {
		rep.Add(export.Row{Kind: export.KindAccount, Indent: 2, Values: vals(e.t("prior_years_unclosed"), prior)})
		addInto(totalEq, prior)
	}
	rep.Add(export.Row{Kind: export.KindAccount, Indent: 2, Values: vals(e.t("current_year_profit"), cyp)})
	addInto(totalEq, cyp)
	rep.Add(export.Row{Kind: export.KindSubtotal, Indent: 1, Bold: true, Values: vals(e.t("total_equity"), totalEq)})

	totalLE := zeros(n)
	addInto(totalLE, totalLiab)
	addInto(totalLE, totalEq)
	rep.Add(export.Row{Kind: export.KindTotal, Bold: true, Values: vals(e.t("total_liabilities_equity"), totalLE)})

	balanced := true
	for i := range dates {
		balanced = balanced && totalAssets[i].Equal(totalLE[i])
	}
	asOf := make([]string, n)
	for i, d := range dates {
		asOf[i] = d.Format("2006-01-02")
	}
	rep.Meta["as_of"] = asOf
	rep.Meta["total_assets"] = fixed(totalAssets...)
	rep.Meta["total_liabilities"] = fixed(totalLiab...)
	rep.Meta["total_equity"] = fixed(totalEq...)
	rep.Meta["total_liabilities_equity"] = fixed(totalLE...)
	rep.Meta["current_year_profit"] = fixed(cyp...)
	rep.Meta["balanced"] = balanced
	rep.Landscape = n > 4
	return rep, nil
}

func colKey(i int) string { return "c" + itoa(i) }

func (h *handlers) balanceSheet(w http.ResponseWriter, r *http.Request) error {
	asOf, err := parseDate(r, "as_of", today())
	if err != nil {
		return err
	}
	cmp, err := parseCompare(r)
	if err != nil {
		return err
	}
	o := BalanceSheetOptions{AsOf: asOf, Compare: cmp, ShowZero: r.URL.Query().Get("show_zero") == "1", Lang: queryLang(r)}
	if r.URL.Query().Get("from") != "" {
		f, err := parseDate(r, "from", asOf)
		if err != nil {
			return err
		}
		if f.After(asOf) {
			return httpjson.Invalid(map[string]string{"from": "after_as_of"})
		}
		o.From = &f
	}
	rep, err := BalanceSheet(r.Context(), h.d.Pool, o)
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

// ---- profit and loss ----

// ProfitLossOptions configures ProfitLoss.
type ProfitLossOptions struct {
	From, To time.Time
	Compare  Compare
	ShowZero bool
	Lang     string
}

// plSpans returns the range of each column.
func plSpans(o ProfitLossOptions) []Span {
	spans := []Span{{From: ptr(o.From), To: o.To}}
	wholeMonths := o.From.Day() == 1 && isMonthEnd(o.To)
	switch {
	case o.Compare.Monthly:
		spans = nil
		for s := o.From; !s.After(o.To) && len(spans) < maxColumns; s = monthStart(s).AddDate(0, 1, 0) {
			end := monthEnd(s)
			if end.After(o.To) {
				end = o.To
			}
			spans = append(spans, Span{From: ptr(s), To: end})
		}
	case o.Compare.Mode == "previous_period":
		months := (o.To.Year()-o.From.Year())*12 + int(o.To.Month()-o.From.Month()) + 1
		days := int(o.To.Sub(o.From).Hours()/24) + 1
		for i := 1; i <= o.Compare.Count; i++ {
			if wholeMonths {
				f := monthStart(o.From).AddDate(0, -months*i, 0)
				spans = append(spans, Span{From: ptr(f), To: monthEnd(f.AddDate(0, months-1, 0))})
			} else {
				spans = append(spans, Span{From: ptr(o.From.AddDate(0, 0, -days*i)), To: o.To.AddDate(0, 0, -days*i)})
			}
		}
	case o.Compare.Mode == "previous_year":
		for i := 1; i <= o.Compare.Count; i++ {
			f := addMonths(o.From, -12*i)
			if o.From.Day() == 1 {
				f = monthStart(f)
			}
			spans = append(spans, Span{From: ptr(f), To: addMonths(o.To, -12*i)})
		}
	}
	return spans
}

// ProfitLoss builds the profit and loss statement (laba rugi) for a range,
// with optional comparison or monthly columns. Year-end closing entries are
// left out so a closed year still shows its result. Meta "net_profit" has
// the result per column.
func ProfitLoss(ctx context.Context, q dbx.Querier, o ProfitLossOptions) (*export.Report, error) {
	e, err := loadEnv(ctx, q, o.Lang)
	if err != nil {
		return nil, err
	}
	spans := plSpans(o)
	n := len(spans)
	maps, err := netByAccount(ctx, q, e.biz.ID, spans, true)
	if err != nil {
		return nil, err
	}
	at := func(id uuid.UUID, cat string) []decimal.Decimal {
		out := make([]decimal.Decimal, n)
		for i := range spans {
			out[i] = natural(cat, maps[i][id])
		}
		return out
	}
	rep := e.newReport("profit_loss", rangePeriod(e.lang, o.From, o.To), fileRange(o.From, o.To))
	rep.Columns = []export.Column{{Key: "account", Label: e.t("col_account"), Type: export.Text}}
	for i, s := range spans {
		rep.Columns = append(rep.Columns, export.Column{Key: colKey(i), Label: spanLabel(e.lang, *s.From, s.To), Type: export.Money})
	}

	rev := e.block(rep, 0, e.t("revenue_section"), e.t("total_revenue"), []string{"revenue"}, n, o.ShowZero, at)
	cogs := e.block(rep, 0, e.t("cogs_section"), e.t("total_cogs"), []string{"cogs"}, n, o.ShowZero, at)
	gross := zeros(n)
	for i := range gross {
		gross[i] = rev[i].Sub(cogs[i])
	}
	rep.Add(export.Row{Kind: export.KindTotal, Bold: true, Values: vals(e.t("gross_profit"), gross)})
	opex := e.block(rep, 0, e.t("opex_section"), e.t("total_opex"), []string{"expense"}, n, o.ShowZero, at)
	operating := zeros(n)
	for i := range operating {
		operating[i] = gross[i].Sub(opex[i])
	}
	rep.Add(export.Row{Kind: export.KindTotal, Bold: true, Values: vals(e.t("operating_profit"), operating)})
	oi := e.block(rep, 0, e.t("other_income_section"), e.t("total_other_income"), []string{"other_income"}, n, o.ShowZero, at)
	oe := e.block(rep, 0, e.t("other_expense_section"), e.t("total_other_expense"), []string{"other_expense"}, n, o.ShowZero, at)
	net := zeros(n)
	for i := range net {
		net[i] = operating[i].Add(oi[i]).Sub(oe[i])
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: vals(e.t("net_profit"), net)}}
	rep.Meta["revenue"] = fixed(rev...)
	rep.Meta["cogs"] = fixed(cogs...)
	rep.Meta["gross_profit"] = fixed(gross...)
	rep.Meta["operating_expenses"] = fixed(opex...)
	rep.Meta["operating_profit"] = fixed(operating...)
	rep.Meta["other_income"] = fixed(oi...)
	rep.Meta["other_expense"] = fixed(oe...)
	rep.Meta["net_profit"] = fixed(net...)
	ranges := make([][2]string, n)
	for i, s := range spans {
		ranges[i] = [2]string{s.From.Format("2006-01-02"), s.To.Format("2006-01-02")}
	}
	rep.Meta["ranges"] = ranges
	rep.Landscape = n > 4
	return rep, nil
}

func (h *handlers) profitLoss(w http.ResponseWriter, r *http.Request) error {
	from, to, err := parseRange(r)
	if err != nil {
		return err
	}
	cmp, err := parseCompare(r)
	if err != nil {
		return err
	}
	rep, err := ProfitLoss(r.Context(), h.d.Pool, ProfitLossOptions{From: from, To: to, Compare: cmp, ShowZero: r.URL.Query().Get("show_zero") == "1", Lang: queryLang(r)})
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}
