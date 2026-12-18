package assets

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

type fixture struct {
	t    *testing.T
	pool *pgxpool.Pool
	ctx  context.Context
	b    tenancy.Business
}

func setup(t *testing.T) *fixture {
	pool := testutil.DB(t)
	ctx, b := testutil.Business(t, pool)
	if err := SeedCategories(ctx, pool, b.ID); err != nil {
		t.Fatal(err)
	}
	return &fixture{t, pool, ctx, b}
}

func (f *fixture) acct(code string) uuid.UUID { return testutil.Account(f.t, f.pool, f.b.ID, code) }
func (f *fixture) bal(code string) string     { return testutil.Balance(f.t, f.pool, f.b.ID, f.acct(code)) }

func (f *fixture) tx(fn func(tx pgx.Tx) error) error {
	return dbx.WithTx(f.ctx, f.pool, fn)
}

func (f *fixture) category(name string) *uuid.UUID {
	cats, err := sqlc.New(f.pool).ListAssetCategories(f.ctx, f.b.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, c := range cats {
		if c.Name == name {
			return &c.ID
		}
	}
	f.t.Fatalf("no category %s", name)
	return nil
}

func (f *fixture) create(in AssetInput) sqlc.FixedAsset {
	f.t.Helper()
	var a sqlc.FixedAsset
	if err := f.tx(func(tx pgx.Tx) (err error) { a, err = CreateAsset(f.ctx, tx, in); return err }); err != nil {
		f.t.Fatalf("create: %v", err)
	}
	return a
}

func (f *fixture) run(through string) RunResult {
	f.t.Helper()
	var res RunResult
	if err := f.tx(func(tx pgx.Tx) (err error) { res, err = RunDepreciation(f.ctx, tx, mon(through)); return err }); err != nil {
		f.t.Fatalf("run: %v", err)
	}
	return res
}

func date(s string) *datex.Date {
	v, err := datex.Parse(s)
	if err != nil {
		panic(err)
	}
	return &v
}
func dp(s string) *decimal.Decimal { v := d(s); return &v }
func sp(s string) *string          { return &s }
func ip(n int32) *int32            { return &n }

func isCode(err error, code string) bool {
	var he *httpjson.Error
	return errors.As(err, &he) && he.Code == code
}

func TestSeededCategoriesUseChart(t *testing.T) {
	f := setup(t)
	cats, err := sqlc.New(f.pool).ListAssetCategories(f.ctx, f.b.ID)
	if err != nil || len(cats) != len(DefaultCategories) {
		t.Fatalf("categories %d %v", len(cats), err)
	}
	// Kendaraan defaults to 1-2003 and 1-2103; Komputer falls back to mappings.
	a := f.create(AssetInput{Name: sp("Mobil"), CategoryID: f.category("Kendaraan"), AcquisitionDate: date("2026-01-10"), Cost: dp("96000000")})
	if a.AssetAccountID != f.acct("1-2003") || a.AccumulatedAccountID != f.acct("1-2103") || a.ExpenseAccountID != f.acct("6-1012") {
		t.Fatal("vehicle accounts")
	}
	if a.UsefulLifeMonths != 96 || a.FiscalGroup != "kelompok_2" || a.Number != "FA/2026/01/0001" {
		t.Fatalf("vehicle defaults %+v", a)
	}
	c := f.create(AssetInput{Name: sp("Laptop"), CategoryID: f.category("Komputer"), AcquisitionDate: date("2026-01-10"), Cost: dp("15000000")})
	if c.AssetAccountID != f.acct("1-2004") || c.AccumulatedAccountID != f.acct("1-2104") {
		t.Fatal("computer should use the mapped defaults")
	}
}

func TestAcquisitionWithCreditAccount(t *testing.T) {
	f := setup(t)
	bank := f.acct("1-1101")
	f.create(AssetInput{Name: sp("Printer"), CategoryID: f.category("Peralatan Kantor"), AcquisitionDate: date("2026-02-01"),
		Cost: dp("4800000"), AcquisitionMode: sp("credit"), CreditAccountID: &bank})
	if got := f.bal("1-2004"); got != "4800000.00" {
		t.Fatalf("asset %s", got)
	}
	if got := f.bal("1-1101"); got != "-4800000.00" {
		t.Fatalf("bank %s", got)
	}
	// Paid elsewhere posts nothing.
	f.create(AssetInput{Name: sp("Meja"), CategoryID: f.category("Peralatan Kantor"), AcquisitionDate: date("2026-02-01"), Cost: dp("1000000")})
	if got := f.bal("1-2004"); got != "4800000.00" {
		t.Fatalf("asset after paid-elsewhere %s", got)
	}
}

func TestRunIsIdempotent(t *testing.T) {
	f := setup(t)
	a := f.create(AssetInput{Name: sp("Laptop"), CategoryID: f.category("Komputer"), AcquisitionDate: date("2026-01-15"),
		Cost: dp("1200000"), UsefulLifeMonths: ip(12)})
	res := f.run("2026-06")
	if len(res.Posted) != 6 || !res.Total.Equal(d("600000")) {
		t.Fatalf("first run %d %s", len(res.Posted), res.Total)
	}
	if res := f.run("2026-06"); len(res.Posted) != 0 {
		t.Fatalf("second run posted %d", len(res.Posted))
	}
	if got := f.bal("6-1012"); got != "600000.00" {
		t.Fatalf("expense %s", got)
	}
	if got := f.bal("1-2104"); got != "-600000.00" {
		t.Fatalf("accum %s", got)
	}
	var n int
	_ = f.pool.QueryRow(f.ctx, `SELECT count(*) FROM journal_entries WHERE business_id = $1 AND source_type = 'depreciation'`, f.b.ID).Scan(&n)
	if n != 6 {
		t.Fatalf("entries %d", n)
	}
	// Entries are dated at month end.
	var last time.Time
	_ = f.pool.QueryRow(f.ctx, `SELECT max(date) FROM journal_entries WHERE business_id = $1 AND source_type = 'depreciation'`, f.b.ID).Scan(&last)
	if last.Format("2006-01-02") != "2026-06-30" {
		t.Fatalf("last date %s", last)
	}
	// Due shows the remaining months.
	due, err := Due(f.ctx, f.pool, mon("2026-12"))
	if err != nil || len(due) != 1 || due[0].Months != 6 {
		t.Fatalf("due %+v %v", due, err)
	}
	f.run("2027-03")
	got, _ := sqlc.New(f.pool).GetFixedAsset(f.ctx, sqlc.GetFixedAssetParams{BusinessID: f.b.ID, ID: a.ID})
	if got.Status != StatusFullyDepreciated || f.bal("1-2104") != "-1200000.00" {
		t.Fatalf("status %s accum %s", got.Status, f.bal("1-2104"))
	}
}

func TestLockDateRefusesRun(t *testing.T) {
	f := setup(t)
	f.create(AssetInput{Name: sp("Laptop"), CategoryID: f.category("Komputer"), AcquisitionDate: date("2026-01-15"), Cost: dp("1200000")})
	lock := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	f.b.LockDate = &lock
	f.ctx = tenancy.With(f.ctx, f.b)
	err := f.tx(func(tx pgx.Tx) error { _, err := RunDepreciation(f.ctx, tx, mon("2026-06")); return err })
	if !isCode(err, "period_locked") {
		t.Fatalf("want period_locked, got %v", err)
	}
	if got := f.bal("6-1012"); got != "0.00" {
		t.Fatalf("nothing should post, expense %s", got)
	}
}

func TestRunSkipsLockedAssets(t *testing.T) {
	f := setup(t)
	cat := f.category("Komputer")
	old := f.create(AssetInput{Name: sp("Laptop lama"), CategoryID: cat, AcquisitionDate: date("2026-01-15"), Cost: dp("1200000")})
	f.create(AssetInput{Name: sp("Laptop baru"), CategoryID: cat, AcquisitionDate: date("2026-05-10"), Cost: dp("1200000")})
	lock := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	f.b.LockDate = &lock
	f.ctx = tenancy.With(f.ctx, f.b)
	var res RunResult
	if err := f.tx(func(tx pgx.Tx) (err error) { res, err = RunDepreciation(f.ctx, tx, mon("2026-06")); return err }); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].AssetID != old.ID {
		t.Fatalf("skipped %+v", res.Skipped)
	}
	if len(res.Posted) == 0 {
		t.Fatal("the unlocked asset should post")
	}
	for _, p := range res.Posted {
		if p.AssetID == old.ID {
			t.Fatal("locked asset posted")
		}
	}
}

func TestDisposalGainAndLoss(t *testing.T) {
	f := setup(t)
	bank := f.acct("1-1101")
	cat := f.category("Peralatan Kantor")
	// 12,000,000 over 48 months = 250,000 a month.
	a := f.create(AssetInput{Name: sp("Mesin fotokopi"), CategoryID: cat, AcquisitionDate: date("2025-01-05"),
		Cost: dp("12000000"), AcquisitionMode: sp("credit"), CreditAccountID: &bank})
	var out sqlc.FixedAsset
	err := f.tx(func(tx pgx.Tx) (err error) {
		out, err = Dispose(f.ctx, tx, a.ID, DisposalInput{Date: *date("2025-12-15"), Type: "sale", Proceeds: d("10000000"), AccountID: &bank})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// Depreciation Jan-Dec 2025 posted first: 3,000,000. Book value 9,000,000,
	// proceeds 10,000,000 -> gain 1,000,000.
	if !out.DisposalGainLoss.Equal(d("1000000")) || out.Status != StatusDisposed {
		t.Fatalf("gain %s status %s", out.DisposalGainLoss, out.Status)
	}
	for code, want := range map[string]string{"1-2004": "0.00", "1-2104": "0.00", "7-1002": "-1000000.00", "6-1012": "3000000.00", "1-1101": "-2000000.00"} {
		if got := f.bal(code); got != want {
			t.Errorf("%s = %s want %s", code, got, want)
		}
	}
	// No depreciation after disposal.
	if res := f.run("2026-12"); len(res.Posted) != 0 {
		t.Fatalf("posted after disposal: %d", len(res.Posted))
	}

	// Undo, then write off at a loss.
	if err := f.tx(func(tx pgx.Tx) error { _, err := UndoDisposal(f.ctx, tx, a.ID); return err }); err != nil {
		t.Fatal(err)
	}
	if f.bal("1-2004") != "12000000.00" || f.bal("7-1002") != "0.00" || f.bal("1-2104") != "-3000000.00" {
		t.Fatal("undo did not restore balances")
	}
	err = f.tx(func(tx pgx.Tx) (err error) {
		out, err = Dispose(f.ctx, tx, a.ID, DisposalInput{Date: *date("2026-02-10"), Type: "write_off"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// Two more months (Jan, Feb 2026): accum 3,500,000, loss 8,500,000.
	if !out.DisposalGainLoss.Equal(d("-8500000")) {
		t.Fatalf("loss %s", out.DisposalGainLoss)
	}
	for code, want := range map[string]string{"1-2004": "0.00", "1-2104": "0.00", "8-1003": "8500000.00", "7-1002": "0.00"} {
		if got := f.bal(code); got != want {
			t.Errorf("%s = %s want %s", code, got, want)
		}
	}
	// Every entry balances (also enforced by the DB trigger).
	var unbalanced int
	_ = f.pool.QueryRow(f.ctx, `SELECT count(*) FROM (SELECT entry_id FROM journal_lines WHERE business_id = $1 GROUP BY entry_id HAVING sum(debit) <> sum(credit)) x`, f.b.ID).Scan(&unbalanced)
	if unbalanced != 0 {
		t.Fatal("unbalanced entries")
	}
}

func TestResetDepreciationAndFinancialEdits(t *testing.T) {
	f := setup(t)
	a := f.create(AssetInput{Name: sp("Laptop"), CategoryID: f.category("Komputer"), AcquisitionDate: date("2026-01-15"), Cost: dp("4800000")})
	f.run("2026-04")
	upd := func(in AssetInput) error {
		return f.tx(func(tx pgx.Tx) error { _, err := UpdateAsset(f.ctx, tx, a.ID, in); return err })
	}
	if err := upd(AssetInput{Cost: dp("6000000")}); !isCode(err, "depreciation_posted") {
		t.Fatalf("want depreciation_posted, got %v", err)
	}
	if err := upd(AssetInput{Location: sp("Gudang"), Name: sp("Laptop kantor")}); err != nil {
		t.Fatalf("non-financial edit: %v", err)
	}
	var n int
	if err := f.tx(func(tx pgx.Tx) (err error) {
		n, err = ResetDepreciation(f.ctx, tx, a.ID, time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC))
		return err
	}); err != nil || n != 2 {
		t.Fatalf("reset after Feb: %d %v", n, err)
	}
	if got := f.bal("6-1012"); got != "200000.00" {
		t.Fatalf("expense after partial reset %s", got)
	}
	if err := f.tx(func(tx pgx.Tx) (err error) { n, err = ResetDepreciation(f.ctx, tx, a.ID, time.Time{}); return err }); err != nil || n != 2 {
		t.Fatalf("reset all: %d %v", n, err)
	}
	if err := upd(AssetInput{Cost: dp("6000000")}); err != nil {
		t.Fatalf("edit after reset: %v", err)
	}
	f.run("2026-01")
	if got := f.bal("6-1012"); got != "125000.00" { // 6,000,000 / 48
		t.Fatalf("expense after re-run %s", got)
	}
}

func TestOpeningAssetAndReports(t *testing.T) {
	f := setup(t)
	obe := f.acct("3-9000")
	// Bought Jan 2024 for 48,000,000 (48 months), brought in at 31 Dec 2025
	// with 24,000,000 already depreciated.
	a := f.create(AssetInput{Name: sp("Server"), CategoryID: f.category("Komputer"), AcquisitionDate: date("2024-01-02"),
		Cost: dp("48000000"), AcquisitionMode: sp("credit"), CreditAccountID: &obe,
		OpeningAsOf: date("2025-12-31"), OpeningAccumulated: dp("24000000"), OpeningFiscalAccumulated: dp("24000000")})
	if f.bal("1-2004") != "48000000.00" || f.bal("1-2104") != "-24000000.00" || f.bal("3-9000") != "-24000000.00" {
		t.Fatal("opening entry")
	}
	res := f.run("2026-12")
	if len(res.Posted) != 12 || !res.Total.Equal(d("12000000")) || res.Posted[0].Month.String() != "2026-01" {
		t.Fatalf("opening run %d %s", len(res.Posted), res.Total)
	}
	// Second asset with a declining fiscal method.
	f.create(AssetInput{Name: sp("Kursi"), CategoryID: f.category("Peralatan Kantor"), AcquisitionDate: date("2026-01-01"),
		Cost: dp("12000000"), UsefulLifeMonths: ip(60), FiscalMethod: sp("declining_balance")})
	f.run("2026-12")

	reg, err := Register(f.ctx, f.pool, time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	// Server: 24M opening + 6M; Kursi: 6 × 200,000.
	if !reg.Cost.Equal(d("60000000")) || !reg.Accumulated.Equal(d("31200000")) || len(reg.Categories) != 2 {
		t.Fatalf("register cost %s accum %s cats %d", reg.Cost, reg.Accumulated, len(reg.Categories))
	}

	rep, err := FiscalCorrection(f.ctx, f.pool, 2026)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]FiscalRow{}
	for _, r := range rep.Rows {
		byName[r.Name] = r
	}
	// Server: commercial 12M; fiscal kelompok 1 GL 25% = 12M, no correction.
	if s := byName["Server"]; !s.Commercial.Equal(d("12000000")) || !s.Fiscal.Equal(d("12000000")) || !s.Correction.IsZero() {
		t.Fatalf("server %+v", s)
	}
	// Kursi: commercial 2,400,000 (60 months), fiscal saldo menurun 50% = 6,000,000:
	// koreksi negatif 3,600,000.
	if k := byName["Kursi"]; !k.Commercial.Equal(d("2400000")) || !k.Fiscal.Equal(d("6000000")) || !k.Correction.Equal(d("-3600000")) {
		t.Fatalf("kursi %+v", k)
	}
	_ = a
}
