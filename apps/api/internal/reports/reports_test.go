package reports_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"github.com/xuri/excelize/v2"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/reports"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

// books is a test business with two years of realistic activity and a
// year-end close of the first year.
type books struct {
	ctx  context.Context
	pool *pgxpool.Pool
	biz  uuid.UUID
	acct map[string]uuid.UUID
}

func setup(t *testing.T) *books {
	t.Helper()
	pool := testutil.DB(t)
	ctx, biz := testutil.Business(t, pool)
	b := &books{ctx: ctx, pool: pool, biz: biz.ID, acct: map[string]uuid.UUID{}}
	for _, code := range []string{"1-1001", "1-1101", "1-1200", "1-1300", "1-1500", "1-2004", "1-2104", "2-1000", "2-1300", "2-2000",
		"3-1000", "3-1100", "3-2000", "3-9000", "4-1000", "4-1001", "5-1000", "6-1000", "6-1001", "6-1012", "7-1000", "8-1000"} {
		b.acct[code] = testutil.Account(t, pool, biz.ID, code)
	}
	type l = ledger.Line
	dr := func(code, amt string) l { return ledger.Dr(b.acct[code], d(amt), "") }
	cr := func(code, amt string) l { return ledger.Cr(b.acct[code], d(amt), "") }
	post := func(date, src string, lines ...l) {
		t.Helper()
		err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
			id := uuid.New()
			_, err := ledger.Post(ctx, tx, ledger.Entry{Date: day(date), SourceType: src, SourceID: &id, SourceNumber: "T-" + date, Memo: src + " " + date, Lines: lines})
			return err
		})
		if err != nil {
			t.Fatalf("post %s %s: %v", date, src, err)
		}
	}
	// 2025
	post("2025-01-01", "opening_balance", dr("1-1101", "50000000"), dr("1-1300", "10000000"), cr("3-9000", "60000000"))
	post("2025-02-10", "sales_invoice", dr("1-1200", "11100000"), cr("4-1000", "10000000"), cr("2-1300", "1100000"), dr("5-1000", "6000000"), cr("1-1300", "6000000"))
	post("2025-03-05", "receive_payment", dr("1-1101", "11100000"), cr("1-1200", "11100000"))
	post("2025-04-01", "purchase_bill", dr("1-1300", "8000000"), dr("1-1500", "880000"), cr("2-1000", "8880000"))
	post("2025-05-15", "expense", dr("6-1001", "3000000"), cr("1-1101", "3000000"))
	post("2025-06-01", "fixed_asset", dr("1-2004", "12000000"), cr("1-1101", "12000000"))
	post("2025-12-20", "manual", dr("1-1101", "100000"), cr("7-1000", "100000"))
	post("2025-12-20", "manual", dr("8-1000", "25000"), cr("1-1101", "25000"))
	post("2025-12-31", "depreciation", dr("6-1012", "1000000"), cr("1-2104", "1000000"))
	// Close 2025: profit 10,000,000 - 6,000,000 - 3,000,000 - 1,000,000 + 100,000 - 25,000 = 75,000.
	if err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error { _, err := ledger.CloseYear(ctx, tx, day("2025-12-31")); return err }); err != nil {
		t.Fatalf("close year: %v", err)
	}
	// 2026
	post("2026-01-10", "sales_invoice", dr("1-1101", "5550000"), cr("4-1001", "5000000"), cr("2-1300", "550000"))
	post("2026-02-01", "purchase_payment", dr("2-1000", "8880000"), cr("1-1101", "8880000"))
	post("2026-03-01", "manual", dr("1-1101", "20000000"), cr("3-1000", "20000000"))
	post("2026-04-01", "manual", dr("1-1101", "15000000"), cr("2-2000", "15000000"))
	post("2026-05-01", "expense", dr("6-1000", "4000000"), cr("1-1101", "4000000"))
	post("2026-06-15", "bank_transfer", dr("1-1001", "2000000"), cr("1-1101", "2000000"))
	post("2026-06-30", "depreciation", dr("6-1012", "500000"), cr("1-2104", "500000"))
	post("2026-07-01", "manual", dr("3-1100", "1000000"), cr("1-1001", "1000000"))
	post("2026-07-10", "sales_invoice", dr("1-1200", "2220000"), cr("4-1000", "2000000"), cr("2-1300", "220000"))
	// 2026 profit: 5,000,000 + 2,000,000 - 4,000,000 - 500,000 = 2,500,000.
	return b
}

func (b *books) balance(t *testing.T, code string, asOf time.Time) decimal.Decimal {
	t.Helper()
	var v decimal.Decimal
	if err := b.pool.QueryRow(context.Background(), `SELECT COALESCE(sum(l.debit - l.credit), 0) FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE l.business_id = $1 AND l.account_id = $2 AND e.date <= $3`, b.biz, b.acct[code], asOf).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func metaStr(t *testing.T, rep *export.Report, key string, i int) decimal.Decimal {
	t.Helper()
	switch v := rep.Meta[key].(type) {
	case string:
		return d(v)
	case []string:
		return d(v[i])
	}
	t.Fatalf("meta %s: %T", key, rep.Meta[key])
	return decimal.Zero
}

// rowValue finds the row for account id and returns its column i amount.
func rowValue(t *testing.T, rep *export.Report, id uuid.UUID, col int) decimal.Decimal {
	t.Helper()
	for _, r := range rep.Rows {
		if r.AccountID != nil && *r.AccountID == id && r.Kind == export.KindAccount {
			return r.Values[col].(decimal.Decimal)
		}
	}
	return decimal.Zero
}

func eq(t *testing.T, what string, got, want decimal.Decimal) {
	t.Helper()
	if !got.Equal(want) {
		t.Errorf("%s: got %s want %s", what, got, want)
	}
}

func TestTrialBalance(t *testing.T) {
	b := setup(t)
	for _, y := range [][2]string{{"2025-01-01", "2025-12-31"}, {"2026-01-01", "2026-12-31"}, {"2025-03-01", "2026-06-30"}} {
		rep, err := reports.TrialBalance(b.ctx, b.pool, reports.TrialBalanceOptions{From: day(y[0]), To: day(y[1])})
		if err != nil {
			t.Fatal(err)
		}
		if rep.Meta["balanced"] != true {
			t.Fatalf("trial balance %v not balanced: %v", y, rep.Meta["totals"])
		}
		if len(rep.Rows) == 0 {
			t.Fatal("no rows")
		}
	}
	rep, _ := reports.TrialBalance(b.ctx, b.pool, reports.TrialBalanceOptions{From: day("2026-01-01"), To: day("2026-12-31")})
	// Revenue accounts start 2026 at zero thanks to the close.
	for _, r := range rep.Rows {
		if *r.AccountID == b.acct["4-1000"] {
			eq(t, "sales opening credit", r.Values[3].(decimal.Decimal), decimal.Zero)
			eq(t, "sales closing credit", r.Values[7].(decimal.Decimal), d("2000000"))
		}
	}
}

func TestBalanceSheetBalances(t *testing.T) {
	b := setup(t)
	for _, date := range []string{"2025-01-01", "2025-06-30", "2025-12-30", "2025-12-31", "2026-01-01", "2026-03-31", "2026-07-15", "2026-12-31"} {
		rep, err := reports.BalanceSheet(b.ctx, b.pool, reports.BalanceSheetOptions{AsOf: day(date)})
		if err != nil {
			t.Fatal(err)
		}
		if rep.Meta["balanced"] != true {
			t.Fatalf("balance sheet %s not balanced: assets %v, L+E %v", date, rep.Meta["total_assets"], rep.Meta["total_liabilities_equity"])
		}
	}
	// Comparison and monthly columns balance too.
	for _, cmp := range []reports.Compare{{Mode: "previous_period", Count: 3}, {Mode: "previous_year", Count: 1}, {Monthly: true}} {
		rep, err := reports.BalanceSheet(b.ctx, b.pool, reports.BalanceSheetOptions{AsOf: day("2026-12-31"), Compare: cmp})
		if err != nil {
			t.Fatal(err)
		}
		if rep.Meta["balanced"] != true {
			t.Fatalf("balance sheet %+v not balanced", cmp)
		}
		if cmp.Monthly && len(rep.Columns) != 13 {
			t.Fatalf("monthly columns: %d", len(rep.Columns))
		}
	}
	// Before the close the 2025 profit is current year profit; after, it is in retained earnings.
	pre, _ := reports.BalanceSheet(b.ctx, b.pool, reports.BalanceSheetOptions{AsOf: day("2025-12-30")})
	eq(t, "cyp 2025-12-30", metaStr(t, pre, "current_year_profit", 0), d("1075000"))
	post, _ := reports.BalanceSheet(b.ctx, b.pool, reports.BalanceSheetOptions{AsOf: day("2026-12-31")})
	eq(t, "retained earnings 2026-12-31", rowValue(t, post, b.acct["3-2000"], 1), d("75000"))
	eq(t, "cyp 2026", metaStr(t, post, "current_year_profit", 0), d("2500000"))
	eq(t, "total assets 2026", metaStr(t, post, "total_assets", 0), b.balance(t, "1-1001", day("2026-12-31")).
		Add(b.balance(t, "1-1101", day("2026-12-31"))).Add(d("2220000")).Add(d("12000000")).Add(d("12000000")).Add(d("880000")).Add(d("-1500000")))
}

func TestProfitLossTiesToEquity(t *testing.T) {
	b := setup(t)
	for _, y := range []struct {
		from, to, prevEnd string
		want              string
	}{{"2025-01-01", "2025-12-31", "2024-12-31", "75000"}, {"2026-01-01", "2026-12-31", "2025-12-31", "2500000"}} {
		pl, err := reports.ProfitLoss(b.ctx, b.pool, reports.ProfitLossOptions{From: day(y.from), To: day(y.to)})
		if err != nil {
			t.Fatal(err)
		}
		net := metaStr(t, pl, "net_profit", 0)
		eq(t, "net profit "+y.from, net, d(y.want))
		start, _ := reports.BalanceSheet(b.ctx, b.pool, reports.BalanceSheetOptions{AsOf: day(y.prevEnd)})
		end, _ := reports.BalanceSheet(b.ctx, b.pool, reports.BalanceSheetOptions{AsOf: day(y.to)})
		reChange := rowValue(t, end, b.acct["3-2000"], 1).Sub(rowValue(t, start, b.acct["3-2000"], 1))
		cyp := metaStr(t, end, "current_year_profit", 0)
		eq(t, "net profit = ΔRE + current year profit "+y.from, reChange.Add(cyp), net)
	}
	pl, _ := reports.ProfitLoss(b.ctx, b.pool, reports.ProfitLossOptions{From: day("2025-01-01"), To: day("2025-12-31")})
	eq(t, "revenue", metaStr(t, pl, "revenue", 0), d("10000000"))
	eq(t, "gross", metaStr(t, pl, "gross_profit", 0), d("4000000"))
	eq(t, "operating", metaStr(t, pl, "operating_profit", 0), d("0"))
	// Monthly columns add up to the year.
	m, _ := reports.ProfitLoss(b.ctx, b.pool, reports.ProfitLossOptions{From: day("2026-01-01"), To: day("2026-12-31"), Compare: reports.Compare{Monthly: true}})
	sum := decimal.Zero
	for i := 0; i < 12; i++ {
		sum = sum.Add(metaStr(t, m, "net_profit", i))
	}
	eq(t, "monthly sum", sum, d("2500000"))
	// Previous year comparison column is 2025.
	c, _ := reports.ProfitLoss(b.ctx, b.pool, reports.ProfitLossOptions{From: day("2026-01-01"), To: day("2026-12-31"), Compare: reports.Compare{Mode: "previous_year", Count: 1}})
	eq(t, "previous year column", metaStr(t, c, "net_profit", 1), d("75000"))
	cp, _ := reports.ProfitLoss(b.ctx, b.pool, reports.ProfitLossOptions{From: day("2026-07-01"), To: day("2026-12-31"), Compare: reports.Compare{Mode: "previous_period", Count: 1}})
	if r := cp.Meta["ranges"].([][2]string); r[1] != [2]string{"2026-01-01", "2026-06-30"} {
		t.Fatalf("previous period range %v", r[1])
	}
}

func TestCashFlowReconciles(t *testing.T) {
	b := setup(t)
	for _, y := range [][2]string{{"2025-01-01", "2025-12-31"}, {"2026-01-01", "2026-12-31"}, {"2025-01-01", "2026-12-31"}, {"2026-06-01", "2026-07-31"}} {
		cf, err := reports.CashFlow(b.ctx, b.pool, reports.CashFlowOptions{From: day(y[0]), To: day(y[1])})
		if err != nil {
			t.Fatal(err)
		}
		cash := b.balance(t, "1-1001", day(y[1])).Add(b.balance(t, "1-1101", day(y[1])))
		eq(t, "cash flow ending cash "+y[0], metaStr(t, cf, "closing_cash", 0), cash)
		if cf.Meta["reconciles"] != true {
			t.Fatalf("cash flow %v does not reconcile", y)
		}
		cs, err := reports.CashSummary(b.ctx, b.pool, reports.CashFlowOptions{From: day(y[0]), To: day(y[1])})
		if err != nil {
			t.Fatal(err)
		}
		eq(t, "cash summary closing "+y[0], metaStr(t, cs, "closing_cash", 0), cash)
		if cs.Meta["reconciles"] != true {
			t.Fatalf("cash summary %v does not reconcile: %v", y, cs.Meta)
		}
	}
	cf, _ := reports.CashFlow(b.ctx, b.pool, reports.CashFlowOptions{From: day("2026-01-01"), To: day("2026-12-31")})
	eq(t, "financing 2026", metaStr(t, cf, "financing", 0), d("34000000")) // capital 20m + loan 15m - drawings 1m
	eq(t, "investing 2026", metaStr(t, cf, "investing", 0), decimal.Zero)
	cs, _ := reports.CashSummary(b.ctx, b.pool, reports.CashFlowOptions{From: day("2026-01-01"), To: day("2026-12-31")})
	// The bank-to-cash transfer is not money in or out.
	eq(t, "money in 2026", metaStr(t, cs, "money_in", 0), d("40550000"))
}

func TestGeneralLedgerRunningBalance(t *testing.T) {
	b := setup(t)
	from, to := day("2026-01-01"), day("2026-12-31")
	rep, err := reports.GeneralLedger(b.ctx, b.pool, reports.GeneralLedgerOptions{From: from, To: to, AccountIDs: []uuid.UUID{b.acct["1-1101"], b.acct["4-1000"]}})
	if err != nil {
		t.Fatal(err)
	}
	opening, lines, err := ledger.AccountLedger(b.ctx, b.pool, b.biz, b.acct["1-1101"], from, to)
	if err != nil {
		t.Fatal(err)
	}
	var got []decimal.Decimal
	var closing decimal.Decimal
	for _, r := range rep.Rows {
		if *r.AccountID != b.acct["1-1101"] {
			continue
		}
		switch r.Kind {
		case export.KindLine:
			got = append(got, r.Values[6].(decimal.Decimal))
		case export.KindSubtotal:
			closing = r.Values[6].(decimal.Decimal)
		}
	}
	if len(got) != len(lines)+1 {
		t.Fatalf("bank lines: got %d want %d", len(got), len(lines)+1)
	}
	eq(t, "opening", got[0], opening)
	for i, l := range lines {
		eq(t, "running balance", got[i+1], l.Balance)
	}
	eq(t, "closing", closing, b.balance(t, "1-1101", to))
	// Revenue is shown credit-positive.
	for _, a := range rep.Meta["accounts"].([]reports.GLAccount) {
		if a.AccountID == b.acct["4-1000"] {
			eq(t, "sales closing", a.Closing, d("2000000"))
		}
	}
}

func TestJournalAndEquity(t *testing.T) {
	b := setup(t)
	j, err := reports.Journal(b.ctx, b.pool, reports.JournalOptions{From: day("2025-01-01"), To: day("2026-12-31")})
	if err != nil {
		t.Fatal(err)
	}
	if j.Meta["total_debit"] != j.Meta["total_credit"] || j.Meta["entries"].(int) != 19 {
		t.Fatalf("journal totals %v / %v, entries %v", j.Meta["total_debit"], j.Meta["total_credit"], j.Meta["entries"])
	}
	yc, _ := reports.Journal(b.ctx, b.pool, reports.JournalOptions{From: day("2025-01-01"), To: day("2026-12-31"), SourceTypes: []string{"year_close"}})
	if yc.Meta["entries"].(int) != 1 {
		t.Fatalf("year close entries %v", yc.Meta["entries"])
	}

	for _, y := range []struct{ asOf, profit string }{{"2025-06-30", "75000"}, {"2026-12-31", "2500000"}} {
		ec, err := reports.EquityChanges(b.ctx, b.pool, reports.EquityChangesOptions{AsOf: day(y.asOf)})
		if err != nil {
			t.Fatal(err)
		}
		eq(t, "equity net profit", metaStr(t, ec, "net_profit", 0), d(y.profit))
		bs, _ := reports.BalanceSheet(b.ctx, b.pool, reports.BalanceSheetOptions{AsOf: day(ec.Meta["to"].(string))})
		eq(t, "equity closing = balance sheet equity", metaStr(t, ec, "closing_total", 0), metaStr(t, bs, "total_equity", 0))
	}
}

func TestExecutiveSummary(t *testing.T) {
	b := setup(t)
	s, _, err := reports.ExecutiveSummary(b.ctx, b.pool, day("2026-07-15"), "")
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "cash", s.CashBank, b.balance(t, "1-1001", day("2026-07-15")).Add(b.balance(t, "1-1101", day("2026-07-15"))))
	eq(t, "receivables", s.Receivables, d("2220000"))
	eq(t, "payables", s.Payables, decimal.Zero)
	eq(t, "this month income", s.ThisMonth.Income, d("2000000"))
	eq(t, "last month profit", s.LastMonth.Profit, d("-500000"))
	if len(s.Series) != 12 || s.Series[0].Month != "2025-08" {
		t.Fatalf("series %d from %s", len(s.Series), s.Series[0].Month)
	}
	// December 2025 excludes the year-end close.
	for _, m := range s.Series {
		if m.Month == "2025-12" {
			eq(t, "dec 2025 profit", m.Profit, d("-925000"))
		}
	}
}

func TestReportExports(t *testing.T) {
	b := setup(t)
	rep, err := reports.BalanceSheet(b.ctx, b.pool, reports.BalanceSheetOptions{AsOf: day("2026-12-31"), Compare: reports.Compare{Mode: "previous_year", Count: 1}, Lang: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.FileName != "Balance_Sheet_2026-12-31" || rep.Title != "Balance Sheet" {
		t.Fatalf("file name %q", rep.FileName)
	}
	var x bytes.Buffer
	if err := export.Render(&x, export.XLSX, rep); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&x)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := f.GetCellValue("Balance Sheet", "A2"); v != "Balance Sheet" {
		t.Fatalf("xlsx title %q", v)
	}
	if v, _ := f.GetCellValue("Balance Sheet", "B5"); v != "31 Dec 2026" {
		t.Fatalf("xlsx header %q", v)
	}
	var c bytes.Buffer
	if err := export.Render(&c, export.CSV, rep); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.String(), "Total assets,") {
		t.Fatal("csv lacks total assets")
	}
	for _, build := range []func() (*export.Report, error){
		func() (*export.Report, error) { return rep, nil },
		func() (*export.Report, error) {
			return reports.GeneralLedger(b.ctx, b.pool, reports.GeneralLedgerOptions{From: day("2025-01-01"), To: day("2026-12-31")})
		},
		func() (*export.Report, error) {
			return reports.TrialBalance(b.ctx, b.pool, reports.TrialBalanceOptions{From: day("2026-01-01"), To: day("2026-12-31")})
		},
	} {
		r, err := build()
		if err != nil {
			t.Fatal(err)
		}
		var p bytes.Buffer
		if err := export.Render(&p, export.PDF, r); err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(p.Bytes(), []byte("%PDF")) || p.Len() < 1000 {
			t.Fatalf("bad pdf for %s", r.Kind)
		}
	}
}
