package expenses

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

type fx struct {
	t    *testing.T
	pool *pgxpool.Pool
	ctx  context.Context
	b    tenancy.Business
}

func setup(t *testing.T) *fx {
	pool := testutil.DB(t)
	ctx, b := testutil.Business(t, pool)
	if err := tax.Seed(ctx, pool, b.ID); err != nil {
		t.Fatal(err)
	}
	return &fx{t, pool, ctx, b}
}

func (f *fx) acct(code string) uuid.UUID { return testutil.Account(f.t, f.pool, f.b.ID, code) }
func (f *fx) bal(code string) string     { return testutil.Balance(f.t, f.pool, f.b.ID, f.acct(code)) }
func (f *fx) taxID(code string) uuid.UUID {
	var id uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `SELECT id FROM taxes WHERE business_id = $1 AND code = $2`, f.b.ID, code).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}
func (f *fx) contact(name string, terms int) uuid.UUID {
	var id uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO contacts (business_id, code, name, is_supplier, payment_terms_days) VALUES ($1, $2, $3, true, $4) RETURNING id`,
		f.b.ID, "V-"+uuid.NewString()[:8], name, terms).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}
func (f *fx) save(id *uuid.UUID, in Input) (View, error) {
	var v View
	err := dbx.WithTx(f.ctx, f.pool, func(tx pgx.Tx) (err error) { v, err = Save(f.ctx, tx, id, in); return err })
	return v, err
}
func (f *fx) mustSave(id *uuid.UUID, in Input) View {
	f.t.Helper()
	v, err := f.save(id, in)
	if err != nil {
		f.t.Fatalf("save: %v", err)
	}
	return v
}
func (f *fx) assertBalancedBooks() {
	f.t.Helper()
	var s string
	if err := f.pool.QueryRow(f.ctx, `SELECT COALESCE(sum(debit - credit), 0)::numeric(20,2)::text FROM journal_lines WHERE business_id = $1`, f.b.ID).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	if s != "0.00" {
		f.t.Fatalf("trial balance does not net to zero: %s", s)
	}
}

func day(s string) datex.Date      { d, _ := datex.Parse(s); return d }
func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func isCode(err error, code string) bool {
	var he *httpjson.Error
	return errors.As(err, &he) && he.Code == code
}

func TestExpenseCreditablePPNAndPPh23(t *testing.T) {
	f := setup(t)
	bank := f.acct("1-1101")
	vendor := f.contact("PT Konsultan Pajak", 0)
	v := f.mustSave(nil, Input{Date: day("2026-12-10"), ContactID: &vendor, PayFromAccountID: &bank, PaymentMethod: "bank_transfer",
		Lines: []LineInput{{AccountID: f.acct("6-1007"), Description: "Jasa konsultan Desember", Amount: dec("10000000"),
			TaxIDs: []uuid.UUID{f.taxID("PPN12"), f.taxID("PPH23-KONSULTAN")}}},
		Slips: []SlipInput{{TaxID: f.taxID("PPH23-KONSULTAN"), SlipNumber: "BP-0001", SlipDate: day("2026-12-10")}}})

	// Code 04 (the supplier default): DPP nilai lain 11/12, PPN 1.100.000; PPh 23 2% of 10.000.000.
	if v.Number != "EXP/2026/12/0001" || v.Status != "paid" || !v.Total.Equal(dec("11100000")) || !v.Withholding.Equal(dec("200000")) || !v.AmountDue.Equal(dec("10900000")) {
		t.Fatalf("expense %+v", v.Expense)
	}
	for code, want := range map[string]string{"6-1007": "10000000.00", "1-1500": "1100000.00", "1-1101": "-10900000.00", "2-1303": "-200000.00"} {
		if got := f.bal(code); got != want {
			t.Errorf("%s = %s, want %s", code, got, want)
		}
	}
	if len(v.Withholdings) != 1 {
		t.Fatalf("withholdings %+v", v.Withholdings)
	}
	w := v.Withholdings[0]
	if w.Kind != tax.KindPPH23 || w.ObjectCode != tax.ObjectCodeJasaKonsultan || !w.Base.Equal(dec("10000000")) || !w.Rate.Equal(dec("2")) ||
		!w.Amount.Equal(dec("200000")) || w.SlipNumber != "BP-0001" || w.SlipDate == nil {
		t.Fatalf("withholding %+v", w)
	}
	f.assertBalancedBooks()

	// Edit: not creditable any more. Repost moves the PPN into the expense.
	no := false
	v = f.mustSave(&v.ID, Input{Date: day("2026-12-10"), ContactID: &vendor, PayFromAccountID: &bank,
		Lines: []LineInput{{AccountID: f.acct("6-1007"), Amount: dec("10000000"), PPNCreditable: &no,
			TaxIDs: []uuid.UUID{f.taxID("PPN12"), f.taxID("PPH23-KONSULTAN")}}}})
	if got := f.bal("6-1007"); got != "11100000.00" {
		t.Fatalf("non-creditable expense %s", got)
	}
	if got := f.bal("1-1500"); got != "0.00" {
		t.Fatalf("ppn in %s", got)
	}
	if got := f.bal("1-1101"); got != "-10900000.00" {
		t.Fatalf("bank after edit %s", got)
	}
	f.assertBalancedBooks()

	// Void reverses everything.
	if err := dbx.WithTx(f.ctx, f.pool, func(tx pgx.Tx) error { return Void(f.ctx, tx, v.ID) }); err != nil {
		t.Fatal(err)
	}
	if f.bal("6-1007") != "0.00" || f.bal("1-1101") != "0.00" || f.bal("2-1303") != "0.00" {
		t.Fatal("void should reverse the expense")
	}
	f.assertBalancedBooks()
}

func TestPayLaterExpenseAndPayment(t *testing.T) {
	f := setup(t)
	vendor := f.contact("CV Listrik", 14)
	v := f.mustSave(nil, Input{Date: day("2026-12-01"), ContactID: &vendor, PayLater: true,
		Lines: []LineInput{{AccountID: f.acct("6-1002"), Description: "Listrik", Amount: dec("500000")}}})
	if v.Status != "unpaid" || v.DueDate == nil || v.DueDate.Format("2006-01-02") != "2026-12-15" {
		t.Fatalf("pay later %+v", v.Expense)
	}
	if f.bal("2-1000") != "-500000.00" || f.bal("6-1002") != "500000.00" {
		t.Fatal("pay later posts to AP")
	}
	pay := func(amount string) (sqlc.ExpensePayment, error) {
		var p sqlc.ExpensePayment
		err := dbx.WithTx(f.ctx, f.pool, func(tx pgx.Tx) (err error) {
			p, err = Pay(f.ctx, tx, v.ID, PaymentInput{Date: day("2026-12-12"), AccountID: f.acct("1-1101"), Amount: dec(amount)})
			return err
		})
		return p, err
	}
	p1, err := pay("200000")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pay("400000"); !isCode(err, "invalid") {
		t.Fatalf("overpay: %v", err)
	}
	got, _ := Get(f.ctx, f.pool, v.ID)
	if got.Status != "partial" || !got.AmountPaid.Equal(dec("200000")) {
		t.Fatalf("partial %+v", got.Expense)
	}
	// Can't edit or void while paid.
	if _, err := f.save(&v.ID, Input{Date: day("2026-12-01"), ContactID: &vendor, PayLater: true,
		Lines: []LineInput{{AccountID: f.acct("6-1002"), Amount: dec("1")}}}); !isCode(err, "has_payments") {
		t.Fatalf("edit with payments: %v", err)
	}
	if _, err := pay("0"); err != nil { // the rest
		t.Fatal(err)
	}
	got, _ = Get(f.ctx, f.pool, v.ID)
	if got.Status != "paid" || f.bal("2-1000") != "0.00" || f.bal("1-1101") != "-500000.00" {
		t.Fatalf("paid %+v ap %s", got.Expense, f.bal("2-1000"))
	}
	// The AP lines carry the contact.
	var n int
	_ = f.pool.QueryRow(f.ctx, `SELECT count(*) FROM journal_lines WHERE business_id = $1 AND account_id = $2 AND contact_id = $3`, f.b.ID, f.acct("2-1000"), vendor).Scan(&n)
	if n != 3 {
		t.Fatalf("AP lines with contact %d", n)
	}
	if err := dbx.WithTx(f.ctx, f.pool, func(tx pgx.Tx) error { return VoidPayment(f.ctx, tx, p1.ID) }); err != nil {
		t.Fatal(err)
	}
	got, _ = Get(f.ctx, f.pool, v.ID)
	if got.Status != "partial" || f.bal("2-1000") != "-200000.00" {
		t.Fatalf("after void payment %+v", got.Expense)
	}
	if err := dbx.WithTx(f.ctx, f.pool, func(tx pgx.Tx) error { return Void(f.ctx, tx, v.ID) }); !isCode(err, "has_payments") {
		t.Fatalf("void with payments: %v", err)
	}
	f.assertBalancedBooks()

	// Overdue action source.
	acts, err := overdueSource(f.ctx, f.pool)
	if err != nil || len(acts) != 1 || acts[0].Count != 1 {
		t.Fatalf("overdue %+v %v", acts, err)
	}
}

func TestExpenseValidationAndLockDate(t *testing.T) {
	f := setup(t)
	if _, err := f.save(nil, Input{Date: day("2026-12-01"), Lines: []LineInput{{AccountID: f.acct("6-1002"), Amount: dec("1")}}}); !isCode(err, "invalid") {
		t.Fatalf("missing pay from: %v", err)
	}
	if _, err := f.save(nil, Input{Date: day("2026-12-01"), PayLater: true, Lines: []LineInput{{AccountID: f.acct("6-1002"), Amount: dec("1")}}}); !isCode(err, "invalid") {
		t.Fatalf("pay later without payee: %v", err)
	}
	header := f.acct("6-0000")
	bank := f.acct("1-1101")
	if _, err := f.save(nil, Input{Date: day("2026-12-01"), PayFromAccountID: &bank, Lines: []LineInput{{AccountID: header, Amount: dec("1")}}}); !isCode(err, "invalid") {
		t.Fatalf("header account: %v", err)
	}
	rev := f.acct("4-1000")
	if _, err := f.save(nil, Input{Date: day("2026-12-01"), PayFromAccountID: &rev, Lines: []LineInput{{AccountID: f.acct("6-1002"), Amount: dec("1")}}}); !isCode(err, "invalid") {
		t.Fatalf("pay from revenue: %v", err)
	}
	lock := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	b := f.b
	b.LockDate = &lock
	ctx := tenancy.With(context.Background(), b)
	err := dbx.WithTx(ctx, f.pool, func(tx pgx.Tx) error {
		_, err := Save(ctx, tx, nil, Input{Date: day("2026-11-20"), PayFromAccountID: &bank, Lines: []LineInput{{AccountID: f.acct("6-1002"), Amount: dec("1")}}})
		return err
	})
	if !isCode(err, "period_locked") {
		t.Fatalf("locked: %v", err)
	}
}

func TestRecurringRun(t *testing.T) {
	f := setup(t)
	bank := f.acct("1-1101")
	tmpl := []byte(`{"pay_from_account_id":"` + bank.String() + `","lines":[{"account_id":"` + f.acct("6-1001").String() + `","amount":"7500000","description":"Sewa kantor"}]}`)
	r, err := sqlc.New(f.pool).InsertExpenseRecurring(f.ctx, sqlc.InsertExpenseRecurringParams{BusinessID: f.b.ID, Name: "Sewa kantor",
		Template: tmpl, DayOfMonth: 31, NextRun: RunOn(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), 31), Active: true})
	if err != nil {
		t.Fatal(err)
	}
	d := &app.Deps{Pool: f.pool}
	// Today is 2026-12-05: October 31 and November 30 are due.
	if _, err := RunRecurring(context.Background(), d, time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	got, _ := sqlc.New(f.pool).GetExpenseRecurring(f.ctx, sqlc.GetExpenseRecurringParams{BusinessID: f.b.ID, ID: r.ID})
	if got.NextRun.Format("2006-01-02") != "2026-12-31" || got.LastError != "" {
		t.Fatalf("next run %s err %q", got.NextRun, got.LastError)
	}
	rows, _ := List(f.ctx, f.pool, ListFilter{})
	if len(rows) != 2 || rows[0].Date.Format("2006-01-02") != "2026-11-30" || rows[1].Date.Format("2006-01-02") != "2026-10-31" {
		t.Fatalf("recurring expenses %+v", rows)
	}
	if f.bal("6-1001") != "15000000.00" {
		t.Fatalf("rent %s", f.bal("6-1001"))
	}
	if FirstRun(time.Date(2026, 2, 20, 0, 0, 0, 0, time.UTC), 15).Format("2006-01-02") != "2026-03-15" ||
		NextRun(time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), 31).Format("2006-01-02") != "2026-02-28" {
		t.Fatal("run dates")
	}
	f.assertBalancedBooks()
}

func TestExpenseReport(t *testing.T) {
	f := setup(t)
	bank := f.acct("1-1101")
	f.mustSave(nil, Input{Date: day("2026-12-02"), PayFromAccountID: &bank, Lines: []LineInput{
		{AccountID: f.acct("6-1002"), Amount: dec("100000")}, {AccountID: f.acct("6-1003"), Amount: dec("250000")}}})
	rep, err := Report(f.ctx, f.pool, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), "account", "id")
	if err != nil || len(rep.Rows) != 2 || !rep.Totals[0].Values[4].(decimal.Decimal).Equal(dec("350000")) {
		t.Fatalf("report %+v %v", rep, err)
	}
	if _, err := Report(f.ctx, f.pool, time.Now(), time.Now(), "payee", "en"); err != nil {
		t.Fatal(err)
	}
}

func callTool(t *testing.T, ctx context.Context, d *app.Deps, name, args string) map[string]any {
	t.Helper()
	for _, tool := range app.MCPTools() {
		if tool.Name == name {
			out, err := tool.Call(ctx, d, []byte(args))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			m, _ := out.(map[string]any)
			return m
		}
	}
	t.Fatalf("tool %s not registered", name)
	return nil
}

func TestMCPTools(t *testing.T) {
	f := setup(t)
	d := &app.Deps{Pool: f.pool}
	out := callTool(t, f.ctx, d, "create_expense", `{"date":"2026-12-03","pay_from_account_code":"1-1001","memo":"Parkir",
		"lines":[{"account_code":"6-1004","amount":"15000"},{"account_code":"6-1007","amount":"1000000","tax_codes":["PPH23-KONSULTAN"]}]}`)
	if out["number"] != "EXP/2026/12/0001" || !out["withholding"].(decimal.Decimal).Equal(dec("20000")) {
		t.Fatalf("create_expense %+v", out)
	}
	if f.bal("1-1001") != "-995000.00" {
		t.Fatalf("cash %s", f.bal("1-1001"))
	}
	out = callTool(t, f.ctx, d, "list_expenses", `{"from":"2026-12-01","to":"2026-12-31"}`)
	if rows := out["expenses"].([]ListRow); len(rows) != 1 {
		t.Fatalf("list_expenses %+v", out)
	}
}
