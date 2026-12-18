package reports

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
)

// ---- cash flow (indirect) ----

// CashFlowOptions configures CashFlow and CashSummary.
type CashFlowOptions struct {
	From, To time.Time
	Lang     string
}

// Cash flow classification. Assumptions of the indirect method used here:
//   - "Cash" is every cash_bank account; transfers between them cancel out.
//   - Operating: net profit, plus depreciation (any movement of the
//     depreciation category is treated as non-cash), plus the change in
//     receivables, inventory, other current assets (prepaid taxes, VAT in,
//     down payments), payables, credit cards and other current liabilities.
//   - Investing: fixed assets (at cost) and other assets. Gains or losses on
//     disposal stay inside net profit; the disposal proceeds therefore show
//     net of that gain in investing.
//   - Financing: long-term liabilities and every equity account (capital,
//     drawings, opening balance equity, direct retained-earnings postings).
//   - Year-end closing entries are left out: they only move profit into
//     retained earnings and never touch cash.
//
// Because every entry balances, the three sections always add up to the
// change in cash and bank balances; Meta "reconciles" checks it anyway.
var (
	cfOperating = []string{"receivable", "inventory", "other_current_asset", "payable", "credit_card", "other_current_liability"}
	cfInvesting = []string{"fixed_asset", "other_asset"}
	cfFinancing = []string{"long_term_liability", "equity"}
)

// CashFlow builds the cash flow statement (arus kas) with the indirect method.
func CashFlow(ctx context.Context, q dbx.Querier, o CashFlowOptions) (*export.Report, error) {
	e, err := loadEnv(ctx, q, o.Lang)
	if err != nil {
		return nil, err
	}
	maps, err := netByAccount(ctx, q, e.biz.ID, []Span{
		{From: ptr(o.From), To: o.To},
		{To: o.From.AddDate(0, 0, -1)},
		{To: o.To},
	}, true)
	if err != nil {
		return nil, err
	}
	move, open, closing := maps[0], maps[1], maps[2]
	// Cash effect of a category: a debit increase in an asset uses cash, a
	// credit increase in a liability or equity provides it.
	effect := func(cat string) decimal.Decimal { return e.sumDC(move, cat).Neg() }

	rep := e.newReport("cash_flow", rangePeriod(e.lang, o.From, o.To), fileRange(o.From, o.To))
	rep.Columns = []export.Column{
		{Key: "description", Label: e.t("col_description"), Type: export.Text},
		{Key: "amount", Label: e.t("col_amount"), Type: export.Money},
	}
	line := func(indent int, label string, v decimal.Decimal) {
		rep.Add(export.Row{Kind: export.KindLine, Indent: indent, Values: []any{label, v}})
	}
	section := func(key, netKey string, cats []string, pre func() decimal.Decimal) decimal.Decimal {
		rep.Add(heading(export.KindGroup, 0, e.t(key), 1))
		total := decimal.Zero
		if pre != nil {
			total = pre()
		}
		for _, c := range cats {
			v := effect(c)
			if v.IsZero() {
				continue
			}
			line(1, e.t("change_in")+" "+lower(e.t("cat_"+c)), v)
			total = total.Add(v)
		}
		rep.Add(export.Row{Kind: export.KindSubtotal, Bold: true, Values: []any{e.t(netKey), total}})
		return total
	}
	netProfit := e.netProfit(move)
	operating := section("operating_activities", "net_operating", cfOperating, func() decimal.Decimal {
		line(1, e.t("net_profit"), netProfit)
		dep := effect("depreciation")
		if !dep.IsZero() {
			line(1, e.t("add_depreciation"), dep)
		}
		return netProfit.Add(dep)
	})
	investing := section("investing_activities", "net_investing", cfInvesting, nil)
	financing := section("financing_activities", "net_financing", cfFinancing, nil)
	net := operating.Add(investing).Add(financing)
	opening := e.sumDC(open, "cash_bank")
	ending := e.sumDC(closing, "cash_bank")
	rep.Totals = []export.Row{
		{Kind: export.KindTotal, Bold: true, Values: []any{e.t("net_change_cash"), net}},
		{Kind: export.KindLine, Values: []any{e.t("cash_beginning"), opening}},
		{Kind: export.KindTotal, Bold: true, Values: []any{e.t("cash_end"), opening.Add(net)}},
	}
	rep.Meta["net_profit"] = netProfit.StringFixed(2)
	rep.Meta["operating"] = operating.StringFixed(2)
	rep.Meta["investing"] = investing.StringFixed(2)
	rep.Meta["financing"] = financing.StringFixed(2)
	rep.Meta["net_change"] = net.StringFixed(2)
	rep.Meta["opening_cash"] = opening.StringFixed(2)
	rep.Meta["closing_cash"] = opening.Add(net).StringFixed(2)
	rep.Meta["cash_bank_balance"] = ending.StringFixed(2)
	rep.Meta["reconciles"] = opening.Add(net).Equal(ending)
	return rep, nil
}

func (h *handlers) cashFlow(w http.ResponseWriter, r *http.Request) error {
	from, to, err := parseRange(r)
	if err != nil {
		return err
	}
	rep, err := CashFlow(r.Context(), h.d.Pool, CashFlowOptions{From: from, To: to, Lang: queryLang(r)})
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

// ---- cash summary (direct) ----

// CashSummary builds the direct-method cash summary: opening balance of each
// cash and bank account, money in and money out grouped by the
// counter-account, and closing balances. For every entry that touches a
// cash_bank account, each non-cash line is a counter-account: a credit is
// money in, a debit money out. Since entries balance, the non-cash lines of
// an entry always add up to its cash movement, so totals reconcile exactly.
// Assumption: an entry that mixes cash with other balance-sheet lines on the
// same side (e.g. part cash, part receivable) attributes each line as-is
// rather than pro rata.
func CashSummary(ctx context.Context, q dbx.Querier, o CashFlowOptions) (*export.Report, error) {
	e, err := loadEnv(ctx, q, o.Lang)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		WITH ce AS (
			SELECT DISTINCT l.entry_id
			FROM journal_lines l
			JOIN journal_entries e ON e.id = l.entry_id
			JOIN accounts a ON a.id = l.account_id
			WHERE l.business_id = $1 AND e.business_id = $1 AND a.category = 'cash_bank'
			  AND e.date BETWEEN $2 AND $3
		)
		SELECT l.account_id,
		       COALESCE(sum(l.credit), 0) AS money_in,
		       COALESCE(sum(l.debit), 0)  AS money_out
		FROM journal_lines l
		JOIN ce ON ce.entry_id = l.entry_id
		JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 AND a.category <> 'cash_bank'
		GROUP BY l.account_id`, e.biz.ID, o.From, o.To)
	if err != nil {
		return nil, err
	}
	in, out := map[uuid.UUID]decimal.Decimal{}, map[uuid.UUID]decimal.Decimal{}
	for rows.Next() {
		var id uuid.UUID
		var i, o decimal.Decimal
		if err := rows.Scan(&id, &i, &o); err != nil {
			rows.Close()
			return nil, err
		}
		in[id], out[id] = i, o
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	maps, err := netByAccount(ctx, q, e.biz.ID, []Span{{To: o.From.AddDate(0, 0, -1)}, {To: o.To}}, false)
	if err != nil {
		return nil, err
	}

	rep := e.newReport("cash_summary", rangePeriod(e.lang, o.From, o.To), fileRange(o.From, o.To))
	rep.Columns = []export.Column{
		{Key: "description", Label: e.t("col_description"), Type: export.Text},
		{Key: "amount", Label: e.t("col_amount"), Type: export.Money},
	}
	balances := func(key string, m map[uuid.UUID]decimal.Decimal) decimal.Decimal {
		rep.Add(heading(export.KindGroup, 0, e.t(key), 1))
		total := decimal.Zero
		for _, a := range e.accountsIn("cash_bank") {
			v := m[a.ID]
			if v.IsZero() {
				continue
			}
			total = total.Add(v)
			rep.Add(export.Row{Kind: export.KindAccount, Indent: 1, AccountID: idPtr(a.ID), Values: []any{e.accountLabel(a), v}})
		}
		rep.Add(export.Row{Kind: export.KindSubtotal, Bold: true, Values: []any{e.t("total_prefix") + " " + lower(e.t(key)), total}})
		return total
	}
	flows := func(key, totalKey string, m map[uuid.UUID]decimal.Decimal) decimal.Decimal {
		rep.Add(heading(export.KindGroup, 0, e.t(key), 1))
		total := decimal.Zero
		for _, a := range e.accounts {
			v := m[a.ID]
			if v.IsZero() {
				continue
			}
			total = total.Add(v)
			rep.Add(export.Row{Kind: export.KindAccount, Indent: 1, AccountID: idPtr(a.ID), Values: []any{e.accountLabel(a), v}})
		}
		rep.Add(export.Row{Kind: export.KindSubtotal, Bold: true, Values: []any{e.t(totalKey), total}})
		return total
	}
	opening := balances("opening_balance", maps[0])
	totalIn := flows("money_in", "total_money_in", in)
	totalOut := flows("money_out", "total_money_out", out)
	closing := balances("closing_balance", maps[1])
	net := totalIn.Sub(totalOut)
	rep.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: []any{e.t("net_change_cash"), net}}}
	rep.Meta["opening_cash"] = opening.StringFixed(2)
	rep.Meta["money_in"] = totalIn.StringFixed(2)
	rep.Meta["money_out"] = totalOut.StringFixed(2)
	rep.Meta["net_change"] = net.StringFixed(2)
	rep.Meta["closing_cash"] = closing.StringFixed(2)
	rep.Meta["reconciles"] = opening.Add(net).Equal(closing)
	return rep, nil
}

func (h *handlers) cashSummary(w http.ResponseWriter, r *http.Request) error {
	from, to, err := parseRange(r)
	if err != nil {
		return err
	}
	rep, err := CashSummary(r.Context(), h.d.Pool, CashFlowOptions{From: from, To: to, Lang: queryLang(r)})
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

// ---- changes in equity ----

// EquityChangesOptions configures EquityChanges. The fiscal year is the one
// containing AsOf.
type EquityChangesOptions struct {
	AsOf time.Time
	Lang string
}

// EquityChanges builds the statement of changes in equity (perubahan
// ekuitas) for one fiscal year: one column per equity account plus
// "unclosed earnings" (P&L not yet closed to retained earnings) and a total;
// rows are the opening balance, net profit, other movements, the year-end
// close and the closing balance. The closing total equals total equity on
// the balance sheet at year end.
func EquityChanges(ctx context.Context, q dbx.Querier, o EquityChangesOptions) (*export.Report, error) {
	e, err := loadEnv(ctx, q, o.Lang)
	if err != nil {
		return nil, err
	}
	start := e.fiscalStart(o.AsOf)
	end := start.AddDate(1, 0, -1)
	all, err := netByAccount(ctx, q, e.biz.ID, []Span{{To: start.AddDate(0, 0, -1)}, {To: end}}, false)
	if err != nil {
		return nil, err
	}
	mv, err := netByAccount(ctx, q, e.biz.ID, []Span{{From: &start, To: end}}, true)
	if err != nil {
		return nil, err
	}
	openM, closeM, moveM := all[0], all[1], mv[0]
	closeOnly := map[uuid.UUID]decimal.Decimal{}
	for _, a := range e.accounts {
		v := closeM[a.ID].Sub(openM[a.ID]).Sub(moveM[a.ID])
		if !v.IsZero() {
			closeOnly[a.ID] = v
		}
	}

	period := rangePeriod(e.lang, start, end)
	rep := e.newReport("equity_changes", period, fileRange(start, end))
	rep.Columns = []export.Column{{Key: "description", Label: e.t("col_description"), Type: export.Text}}
	var cols []uuid.UUID
	for _, a := range e.accountsIn("equity") {
		if openM[a.ID].IsZero() && closeM[a.ID].IsZero() && moveM[a.ID].IsZero() {
			continue
		}
		cols = append(cols, a.ID)
		rep.Columns = append(rep.Columns, export.Column{Key: a.Code, Label: e.accountName(a), Type: export.Money})
	}
	rep.Columns = append(rep.Columns,
		export.Column{Key: "unclosed_earnings", Label: e.t("undistributed_profit"), Type: export.Money},
		export.Column{Key: "total", Label: e.t("col_total"), Type: export.Money})
	row := func(kind, key string, m map[uuid.UUID]decimal.Decimal, profit decimal.Decimal) []decimal.Decimal {
		v := make([]decimal.Decimal, 0, len(cols)+2)
		total := decimal.Zero
		for _, id := range cols {
			x := m[id].Neg()
			v = append(v, x)
			total = total.Add(x)
		}
		v = append(v, profit, total.Add(profit))
		rep.Add(export.Row{Kind: kind, Bold: kind != export.KindLine, Values: vals(e.t(key), v)})
		return v
	}
	none := map[uuid.UUID]decimal.Decimal{}
	row(export.KindSubtotal, "equity_opening", openM, e.netProfit(openM))
	row(export.KindLine, "equity_profit", none, e.netProfit(moveM))
	row(export.KindLine, "equity_movements", moveM, decimal.Zero)
	row(export.KindLine, "equity_close", closeOnly, e.netProfit(closeOnly))
	closing := row(export.KindTotal, "equity_closing", closeM, e.netProfit(closeM))
	rep.Meta["from"] = start.Format("2006-01-02")
	rep.Meta["to"] = end.Format("2006-01-02")
	rep.Meta["net_profit"] = e.netProfit(moveM).StringFixed(2)
	rep.Meta["closing_total"] = closing[len(closing)-1].StringFixed(2)
	rep.Landscape = len(rep.Columns) > 5
	return rep, nil
}

func (h *handlers) equityChanges(w http.ResponseWriter, r *http.Request) error {
	asOf, err := parseDate(r, "as_of", today())
	if err != nil {
		return err
	}
	if y := r.URL.Query().Get("year"); y != "" {
		// ?year=Y is the fiscal year that ends in calendar year Y.
		n, err := strconv.Atoi(y)
		if err != nil || n < 1900 || n > 2200 {
			return httpjson.Invalid(map[string]string{"year": "invalid"})
		}
		asOf = time.Date(n, 12, 31, 0, 0, 0, 0, time.UTC)
		e, err := loadEnv(r.Context(), h.d.Pool, "")
		if err != nil {
			return err
		}
		if e.fyMonth != time.January {
			asOf = time.Date(n, e.fyMonth, 0, 0, 0, 0, 0, time.UTC) // last day of the month before the start month
		}
	}
	rep, err := EquityChanges(r.Context(), h.d.Pool, EquityChangesOptions{AsOf: asOf, Lang: queryLang(r)})
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

// ---- executive summary ----

// PeriodFigures are income, expenses and profit for a period. Income is
// revenue plus other income; expenses are COGS, operating and other
// expenses; profit is their difference (net profit).
type PeriodFigures struct {
	Income   decimal.Decimal `json:"income"`
	Expenses decimal.Decimal `json:"expenses"`
	Profit   decimal.Decimal `json:"profit"`
}

// MonthFigures is one month of the 12-month series.
type MonthFigures struct {
	Month string `json:"month"` // YYYY-MM
	PeriodFigures
}

// AccountBalance is a cash or bank account balance.
type AccountBalance struct {
	AccountID uuid.UUID       `json:"account_id"`
	Code      string          `json:"code"`
	Name      string          `json:"name"`
	Balance   decimal.Decimal `json:"balance"`
}

// Summary is the dashboard's executive summary.
type Summary struct {
	AsOf         string           `json:"as_of"`
	CashBank     decimal.Decimal  `json:"cash_bank"`
	CashAccounts []AccountBalance `json:"cash_accounts"`
	ThisMonth    PeriodFigures    `json:"this_month"`
	LastMonth    PeriodFigures    `json:"last_month"`
	Receivables  decimal.Decimal  `json:"receivables"`
	Payables     decimal.Decimal  `json:"payables"`
	Series       []MonthFigures   `json:"series"`
}

// ExecutiveSummary computes the dashboard figures as of asOf: cash and bank
// balances, this month (to asOf) against last month, receivable and payable
// balances (receivable and payable categories) and a 12-month series ending
// with asOf's month. Year-end closes are excluded from the P&L figures.
func ExecutiveSummary(ctx context.Context, q dbx.Querier, asOf time.Time, lang string) (Summary, *export.Report, error) {
	e, err := loadEnv(ctx, q, lang)
	if err != nil {
		return Summary{}, nil, err
	}
	thisStart := monthStart(asOf)
	spans := []Span{{To: asOf}}
	first := thisStart.AddDate(0, -11, 0)
	for m := first; !m.After(thisStart); m = m.AddDate(0, 1, 0) {
		end := monthEnd(m)
		if end.After(asOf) {
			end = asOf
		}
		spans = append(spans, Span{From: ptr(m), To: end})
	}
	bal, err := netByAccount(ctx, q, e.biz.ID, spans[:1], false)
	if err != nil {
		return Summary{}, nil, err
	}
	months, err := netByAccount(ctx, q, e.biz.ID, spans[1:], true)
	if err != nil {
		return Summary{}, nil, err
	}
	figures := func(m map[uuid.UUID]decimal.Decimal) PeriodFigures {
		inc := e.sumNatural(m, "revenue", "other_income")
		exp := e.sumNatural(m, "cogs", "expense", "other_expense")
		return PeriodFigures{Income: inc, Expenses: exp, Profit: inc.Sub(exp)}
	}
	s := Summary{AsOf: asOf.Format("2006-01-02"), CashAccounts: []AccountBalance{}}
	for _, a := range e.accountsIn("cash_bank") {
		v := bal[0][a.ID]
		s.CashBank = s.CashBank.Add(v)
		if !v.IsZero() || (!a.IsHeader && !a.IsArchived) {
			s.CashAccounts = append(s.CashAccounts, AccountBalance{AccountID: a.ID, Code: a.Code, Name: e.accountName(a), Balance: v})
		}
	}
	s.Receivables = e.sumNatural(bal[0], "receivable")
	s.Payables = e.sumNatural(bal[0], "payable")
	for i, m := range months {
		s.Series = append(s.Series, MonthFigures{Month: spans[i+1].From.Format("2006-01"), PeriodFigures: figures(m)})
	}
	s.ThisMonth = s.Series[len(s.Series)-1].PeriodFigures
	s.LastMonth = s.Series[len(s.Series)-2].PeriodFigures

	rep := e.newReport("executive_summary", asOfPeriod(e.lang, asOf), asOf.Format("2006-01-02"))
	rep.Columns = []export.Column{
		{Key: "metric", Label: e.t("col_metric"), Type: export.Text},
		{Key: "this_month", Label: e.t("col_this_month"), Type: export.Money},
		{Key: "last_month", Label: e.t("col_last_month"), Type: export.Money},
	}
	rep.Add(export.Row{Kind: export.KindLine, Values: []any{e.t("income"), s.ThisMonth.Income, s.LastMonth.Income}})
	rep.Add(export.Row{Kind: export.KindLine, Values: []any{e.t("expenses"), s.ThisMonth.Expenses, s.LastMonth.Expenses}})
	rep.Add(export.Row{Kind: export.KindSubtotal, Bold: true, Values: []any{e.t("profit"), s.ThisMonth.Profit, s.LastMonth.Profit}})
	rep.Add(export.Row{Kind: export.KindLine, Values: []any{e.t("cash_bank_balance"), s.CashBank, nil}})
	rep.Add(export.Row{Kind: export.KindLine, Values: []any{e.t("receivables"), s.Receivables, nil}})
	rep.Add(export.Row{Kind: export.KindLine, Values: []any{e.t("payables"), s.Payables, nil}})
	for _, m := range s.Series {
		t, _ := time.Parse("2006-01", m.Month)
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{monthLabel(e.lang, t) + " · " + e.t("profit"), m.Profit, nil}})
	}
	rep.Meta["summary"] = s
	return s, rep, nil
}

func (h *handlers) executiveSummary(w http.ResponseWriter, r *http.Request) error {
	asOf, err := parseDate(r, "as_of", today())
	if err != nil {
		return err
	}
	s, rep, err := ExecutiveSummary(r.Context(), h.d.Pool, asOf, queryLang(r))
	if err != nil {
		return err
	}
	if f, _ := export.FormatFrom(r); f == export.JSON {
		httpjson.OK(w, s)
		return nil
	}
	return export.Respond(w, r, rep)
}
