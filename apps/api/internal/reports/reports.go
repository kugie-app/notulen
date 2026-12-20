// Package reports builds the ledger-based financial reports (trial balance,
// balance sheet, profit and loss, cash flow, general ledger, journal,
// changes in equity) and the dashboard's executive summary. Every report is
// an *export.Report, so each endpoint can answer in JSON, XLSX, CSV or PDF
// (?format=). Amounts are computed from journal_lines only; documents never
// feed reports directly.
//
// Sign conventions: the ledger stores debit and credit; reports show every
// account in its normal direction (assets and expenses debit-positive,
// liabilities, equity and income credit-positive), so a contra balance shows
// as a negative number.
//
// Year-end closing entries (source_type "year_close") are included in
// balance-based reports (balance sheet, trial balance, general ledger,
// journal) and excluded from period-activity reports (profit and loss, cash
// flow, the profit line of changes in equity), so a closed year still shows
// its profit.
package reports

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.Register(app.Module{Name: "reports", Mount: Mount})
}

// Mount adds the /reports/... endpoints. All need reports:view.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	r.Route("/reports", func(r chi.Router) {
		r.Use(tenancy.Require(tenancy.ModReports, tenancy.View))
		r.Method("GET", "/trial-balance", httpjson.Handler(h.trialBalance))
		r.Method("GET", "/balance-sheet", httpjson.Handler(h.balanceSheet))
		r.Method("GET", "/profit-loss", httpjson.Handler(h.profitLoss))
		r.Method("GET", "/cash-flow", httpjson.Handler(h.cashFlow))
		r.Method("GET", "/cash-summary", httpjson.Handler(h.cashSummary))
		r.Method("GET", "/general-ledger", httpjson.Handler(h.generalLedger))
		r.Method("GET", "/journal", httpjson.Handler(h.journal))
		r.Method("GET", "/equity-changes", httpjson.Handler(h.equityChanges))
		r.Method("GET", "/executive-summary", httpjson.Handler(h.executiveSummary))
	})
}

type handlers struct{ d *app.Deps }

// Span is an inclusive date range. A nil From means "since the beginning".
type Span struct {
	From *time.Time
	To   time.Time
}

// env is what every report needs: the business, its accounts and labels.
type env struct {
	ctx      context.Context
	q        dbx.Querier
	biz      tenancy.Business
	lang     string
	fyMonth  time.Month
	accounts []sqlc.Account
	byID     map[uuid.UUID]sqlc.Account
}

// loadEnv reads the chart of accounts and fiscal settings for the business in
// ctx. lang "" uses the business locale.
func loadEnv(ctx context.Context, q dbx.Querier, lang string) (*env, error) {
	b := tenancy.From(ctx)
	if lang != "id" && lang != "en" {
		lang = b.Locale
	}
	if lang != "en" {
		lang = "id"
	}
	var fy int16
	if err := q.QueryRow(ctx, `SELECT fiscal_year_start FROM businesses WHERE id = $1`, b.ID).Scan(&fy); err != nil {
		return nil, err
	}
	accts, err := sqlc.New(q).ListAccounts(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	e := &env{ctx: ctx, q: q, biz: b, lang: lang, fyMonth: time.Month(fy), accounts: accts, byID: map[uuid.UUID]sqlc.Account{}}
	for _, a := range accts {
		e.byID[a.ID] = a
	}
	return e, nil
}

// fiscalStart returns the first day of the fiscal year containing d.
func (e *env) fiscalStart(d time.Time) time.Time {
	s := time.Date(d.Year(), e.fyMonth, 1, 0, 0, 0, 0, time.UTC)
	if s.After(d) {
		s = s.AddDate(-1, 0, 0)
	}
	return s
}

func (e *env) t(key string) string { return label(e.lang, key) }

func (e *env) accountName(a sqlc.Account) string {
	if e.lang == "en" && a.NameEn != "" {
		return a.NameEn
	}
	return a.Name
}

func (e *env) accountLabel(a sqlc.Account) string { return a.Code + " " + e.accountName(a) }

// newReport fills the title block. fileSuffix is appended to the
// localized file name, e.g. "2026-12-31".
func (e *env) newReport(kind, period, fileSuffix string) *export.Report {
	title := e.t(kind)
	b := e.biz
	b.Locale = e.lang
	return &export.Report{
		Kind: kind, Title: title, Business: e.biz.Name, Period: period, Lang: e.lang,
		Footer:      app.Footer(b),
		FileName:    strings.ReplaceAll(title, " ", "_") + "_" + fileSuffix,
		GeneratedAt: time.Now().UTC(),
		Meta:        map[string]any{},
	}
}

// accountsIn returns non-archived-or-used accounts of the given categories in code order.
func (e *env) accountsIn(cats ...string) []sqlc.Account {
	set := map[string]bool{}
	for _, c := range cats {
		set[c] = true
	}
	var out []sqlc.Account
	for _, a := range e.accounts {
		if set[a.Category] {
			out = append(out, a)
		}
	}
	return out
}

// natural converts debit-minus-credit to the account's normal direction.
func natural(category string, dc decimal.Decimal) decimal.Decimal {
	if ledger.NormalDebit(category) {
		return dc
	}
	return dc.Neg()
}

var plCategories = []string{"revenue", "other_income", "cogs", "expense", "other_expense"}

func isPL(cat string) bool { return !ledger.IsBalanceSheet(cat) }

// netByAccount returns debit-minus-credit per account for each span, in one
// pass over the ledger. excludeClose leaves out year-end closing entries.
func netByAccount(ctx context.Context, q dbx.Querier, businessID uuid.UUID, spans []Span, excludeClose bool) ([]map[uuid.UUID]decimal.Decimal, error) {
	out := make([]map[uuid.UUID]decimal.Decimal, len(spans))
	for i := range out {
		out[i] = map[uuid.UUID]decimal.Decimal{}
	}
	if len(spans) == 0 {
		return out, nil
	}
	args := []any{businessID}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	maxTo := spans[0].To
	var minFrom *time.Time
	allFrom := true
	cols := make([]string, len(spans))
	for i, s := range spans {
		cond := "e.date <= " + arg(s.To)
		if s.From != nil {
			cond += " AND e.date >= " + arg(*s.From)
			if minFrom == nil || s.From.Before(*minFrom) {
				f := *s.From
				minFrom = &f
			}
		} else {
			allFrom = false
		}
		if s.To.After(maxTo) {
			maxTo = s.To
		}
		cols[i] = fmt.Sprintf("COALESCE(sum(l.debit - l.credit) FILTER (WHERE %s), 0)", cond)
	}
	where := "l.business_id = $1 AND e.business_id = $1 AND e.date <= " + arg(maxTo)
	if allFrom && minFrom != nil {
		where += " AND e.date >= " + arg(*minFrom)
	}
	if excludeClose {
		where += " AND e.source_type <> 'year_close'"
	}
	sql := "SELECT l.account_id, " + strings.Join(cols, ", ") + `
		FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE ` + where + ` GROUP BY l.account_id`
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		vals := make([]decimal.Decimal, len(spans))
		dest := []any{&id}
		for i := range vals {
			dest = append(dest, &vals[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		for i, v := range vals {
			if !v.IsZero() {
				out[i][id] = v
			}
		}
	}
	return out, rows.Err()
}

// sumNatural adds the natural balances of accounts in cats.
func (e *env) sumNatural(bal map[uuid.UUID]decimal.Decimal, cats ...string) decimal.Decimal {
	s := decimal.Zero
	for _, a := range e.accountsIn(cats...) {
		s = s.Add(natural(a.Category, bal[a.ID]))
	}
	return s
}

// sumDC adds debit-minus-credit over accounts in cats.
func (e *env) sumDC(bal map[uuid.UUID]decimal.Decimal, cats ...string) decimal.Decimal {
	s := decimal.Zero
	for _, a := range e.accountsIn(cats...) {
		s = s.Add(bal[a.ID])
	}
	return s
}

// netProfit is income minus expenses from a debit-minus-credit map.
func (e *env) netProfit(bal map[uuid.UUID]decimal.Decimal) decimal.Decimal {
	return e.sumDC(bal, plCategories...).Neg()
}

// ---- request parsing ----

func queryLang(r *http.Request) string { return r.URL.Query().Get("lang") }

func parseDate(r *http.Request, key string, def time.Time) (time.Time, error) {
	return dateArg(key, r.URL.Query().Get(key), def)
}

// dateArg parses a YYYY-MM-DD value for field key; blank gives def.
func dateArg(key, v string, def time.Time) (time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return def, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return def, httpjson.Invalid(map[string]string{key: "invalid_date"})
	}
	return t, nil
}

func today() time.Time {
	n := time.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// parseRange reads ?from=&to=, defaulting to the current month.
func parseRange(r *http.Request) (time.Time, time.Time, error) {
	return rangeArgs(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
}

// rangeArgs parses from/to (YYYY-MM-DD), defaulting from to the first of
// this month and to to the end of from's month.
func rangeArgs(fromS, toS string) (time.Time, time.Time, error) {
	t := today()
	from, err := dateArg("from", fromS, time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return from, from, err
	}
	to, err := dateArg("to", toS, monthEnd(from))
	if err != nil {
		return from, to, err
	}
	if to.Before(from) {
		return from, to, httpjson.Invalid(map[string]string{"to": "before_from"})
	}
	if to.Sub(from) > 366*10*24*time.Hour {
		return from, to, httpjson.Invalid(map[string]string{"to": "range_too_long"})
	}
	return from, to, nil
}

// Compare is the comparison request shared by balance sheet and P&L.
type Compare struct {
	// Mode is "", "previous_period" or "previous_year".
	Mode  string
	Count int
	// Monthly splits the period into month columns.
	Monthly bool
}

func parseCompare(r *http.Request) (Compare, error) {
	q := r.URL.Query()
	c := Compare{Mode: q.Get("compare"), Count: 1, Monthly: q.Get("columns") == "monthly"}
	if v := q.Get("compare_count"); v != "" {
		if _, err := fmt.Sscan(v, &c.Count); err != nil {
			c.Count = 0 // reported by validate, after the mode
		}
	}
	return c, c.validate()
}

// validate checks the mode, a count of 1 to 12 and that monthly columns are
// not combined with a comparison.
func (c Compare) validate() error {
	switch c.Mode {
	case "", "previous_period", "previous_year":
	default:
		return httpjson.Invalid(map[string]string{"compare": "invalid"})
	}
	if c.Count < 1 || c.Count > 12 {
		return httpjson.Invalid(map[string]string{"compare_count": "invalid"})
	}
	if c.Monthly && c.Mode != "" {
		return httpjson.Invalid(map[string]string{"columns": "monthly_with_compare"})
	}
	return nil
}

func parseUUIDs(r *http.Request, key string) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, v := range r.URL.Query()[key] {
		for _, p := range strings.Split(v, ",") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			id, err := uuid.Parse(p)
			if err != nil {
				return nil, httpjson.Invalid(map[string]string{key: "invalid_id"})
			}
			out = append(out, id)
		}
	}
	return out, nil
}

// ---- dates ----

func monthEnd(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC)
}

func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func isMonthEnd(t time.Time) bool { return t.Equal(monthEnd(t)) }

// addMonths moves t by n months, clamping to the month's last day; a month
// end stays a month end.
func addMonths(t time.Time, n int) time.Time {
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	last := monthEnd(first)
	if isMonthEnd(t) || t.Day() > last.Day() {
		return last
	}
	return time.Date(first.Year(), first.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func ptr(t time.Time) *time.Time { return &t }

// ---- generic row helpers ----

func vals(label any, amounts []decimal.Decimal) []any {
	out := make([]any, 0, len(amounts)+1)
	out = append(out, label)
	for _, a := range amounts {
		out = append(out, a)
	}
	return out
}

func allZero(ds []decimal.Decimal) bool {
	for _, d := range ds {
		if !d.IsZero() {
			return false
		}
	}
	return true
}

func zeros(n int) []decimal.Decimal {
	out := make([]decimal.Decimal, n)
	for i := range out {
		out[i] = decimal.Zero
	}
	return out
}

func addInto(dst, src []decimal.Decimal) {
	for i := range dst {
		dst[i] = dst[i].Add(src[i])
	}
}

func idPtr(id uuid.UUID) *uuid.UUID { return &id }

// fixed renders amounts as 2-place strings for Meta.
func fixed(ds ...decimal.Decimal) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.StringFixed(2)
	}
	return out
}

func itoa(i int) string { return strconv.Itoa(i) }

// lower lower-cases the first letter, for "Total kas dan bank".
func lower(s string) string {
	r := []rune(s)
	if len(r) > 0 {
		r[0] = unicode.ToLower(r[0])
	}
	return string(r)
}
