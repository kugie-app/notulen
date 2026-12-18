package assets

import (
	"testing"

	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/money"
)

func mon(s string) Month {
	m, err := ParseMonth(s)
	if err != nil {
		panic(err)
	}
	return m
}

func d(s string) decimal.Decimal { return money.MustParse(s) }

// yearly sums rows by calendar year.
func yearly(rows []Row) map[int]string {
	out := map[int]decimal.Decimal{}
	for _, r := range rows {
		out[r.Month.Year()] = out[r.Month.Year()].Add(r.Amount)
	}
	s := map[int]string{}
	for y, v := range out {
		s[y] = v.StringFixed(2)
	}
	return s
}

func TestStraightLineRoundingDriftInLastMonth(t *testing.T) {
	p := CommercialPlan(StraightLine, d("10000000"), d("0"), mon("2026-01"), 36, false)
	rows := p.Rows()
	if len(rows) != 36 {
		t.Fatalf("rows = %d", len(rows))
	}
	for i := 0; i < 35; i++ {
		if !rows[i].Amount.Equal(d("277777.78")) {
			t.Fatalf("month %d = %s", i, rows[i].Amount)
		}
	}
	if got := rows[35].Amount.StringFixed(2); got != "277777.70" {
		t.Fatalf("last month = %s, want 277777.70", got)
	}
	if !Sum(rows).Equal(d("10000000")) || !rows[35].BookValue.IsZero() {
		t.Fatalf("sum %s, book value %s", Sum(rows), rows[35].BookValue)
	}

	// With residual value: depreciable amount is cost - residual.
	p = CommercialPlan(StraightLine, d("1000000"), d("100000"), mon("2026-03"), 7, false)
	rows = p.Rows()
	if !Sum(rows).Equal(d("900000")) || !rows[6].BookValue.Equal(d("100000")) {
		t.Fatalf("sum %s, last bv %s", Sum(rows), rows[6].BookValue)
	}
	if rows[0].Month.String() != "2026-03" || rows[6].Month.String() != "2026-09" {
		t.Fatalf("months %s..%s", rows[0].Month, rows[6].Month)
	}
}

func TestStraightLineOpeningAsset(t *testing.T) {
	// 12,000,000 over 12 months, 4 months (4,000,000) already depreciated.
	through := mon("2026-04")
	p := CommercialPlan(StraightLine, d("12000000"), d("0"), mon("2026-01"), 12, false)
	p.OpeningAccum, p.OpeningThrough = d("4000000"), &through
	rows := p.Rows()
	if len(rows) != 8 || rows[0].Month.String() != "2026-05" || !rows[0].Amount.Equal(d("1000000")) {
		t.Fatalf("rows %+v", rows)
	}
	if !rows[7].Accumulated.Equal(d("12000000")) {
		t.Fatalf("accum %s", rows[7].Accumulated)
	}
}

func TestDoubleDecliningWithSwitch(t *testing.T) {
	// 10,000,000, no residual, 5 years: rate 40%.
	// Y1 4,000,000 / Y2 2,400,000 / Y3 1,440,000 (SL 1,200,000 is less)
	// Y4 DDB 864,000 < SL 1,080,000 -> switch / Y5 1,080,000.
	p := CommercialPlan(DecliningBalance, d("10000000"), d("0"), mon("2026-01"), 60, true)
	got := yearly(p.Rows())
	want := map[int]string{2026: "4000000.00", 2027: "2400000.00", 2028: "1440000.00", 2029: "1080000.00", 2030: "1080000.00"}
	for y, w := range want {
		if got[y] != w {
			t.Errorf("%d: got %s want %s", y, got[y], w)
		}
	}
	rows := p.Rows()
	if !Sum(rows).Equal(d("10000000")) || !rows[len(rows)-1].BookValue.IsZero() {
		t.Fatalf("sum %s", Sum(rows))
	}

	// Without the switch the last year takes the remainder.
	p = CommercialPlan(DecliningBalance, d("10000000"), d("0"), mon("2026-01"), 60, false)
	got = yearly(p.Rows())
	if got[2029] != "864000.00" || got[2030] != "1296000.00" {
		t.Fatalf("no switch: %v", got)
	}

	// Residual value is never crossed.
	p = CommercialPlan(DecliningBalance, d("10000000"), d("1000000"), mon("2026-07"), 60, true)
	rows = p.Rows()
	if !rows[len(rows)-1].BookValue.Equal(d("1000000")) || !Sum(rows).Equal(d("9000000")) {
		t.Fatalf("residual: bv %s sum %s", rows[len(rows)-1].BookValue, Sum(rows))
	}
	for _, r := range rows {
		if r.Amount.IsNegative() {
			t.Fatalf("negative month %v", r)
		}
	}
}

func TestFiscalKelompok1(t *testing.T) {
	cost := d("100000000")
	// Garis lurus 25% a year over 4 years.
	gl := FiscalPlan("kelompok_1", StraightLine, cost, mon("2024-01"), 1).Rows()
	got := yearly(gl)
	for _, y := range []int{2024, 2025, 2026, 2027} {
		if got[y] != "25000000.00" {
			t.Errorf("GL %d = %s", y, got[y])
		}
	}
	if len(gl) != 48 || !Sum(gl).Equal(cost) {
		t.Fatalf("GL rows %d sum %s", len(gl), Sum(gl))
	}

	// Saldo menurun 50%: 50M, 25M, 12.5M, and the last year takes the rest.
	sm := FiscalPlan("kelompok_1", DecliningBalance, cost, mon("2024-01"), 1).Rows()
	got = yearly(sm)
	want := map[int]string{2024: "50000000.00", 2025: "25000000.00", 2026: "12500000.00", 2027: "12500000.00"}
	for y, w := range want {
		if got[y] != w {
			t.Errorf("SM %d = %s want %s", y, got[y], w)
		}
	}
	if !Sum(sm).Equal(cost) {
		t.Fatalf("SM sum %s", Sum(sm))
	}

	// Acquired in July: first tax year is pro rata (6/12), and the life ends
	// June 2028, whose tax year takes the remaining book value.
	sm = FiscalPlan("kelompok_1", DecliningBalance, cost, mon("2024-07"), 1).Rows()
	got = yearly(sm)
	want = map[int]string{2024: "25000000.00", 2025: "37500000.00", 2026: "18750000.00", 2027: "9375000.00", 2028: "9375000.00"}
	for y, w := range want {
		if got[y] != w {
			t.Errorf("SM July %d = %s want %s", y, got[y], w)
		}
	}
	if sm[len(sm)-1].Month.String() != "2028-06" {
		t.Fatalf("last month %s", sm[len(sm)-1].Month)
	}
}

func TestFiscalBuildingsAndLand(t *testing.T) {
	if rows := FiscalPlan("tanah", StraightLine, d("500000000"), mon("2026-01"), 1).Rows(); len(rows) != 0 {
		t.Fatal("land must not depreciate")
	}
	// Buildings only use garis lurus even when saldo menurun is asked for.
	rows := FiscalPlan("bangunan_permanen", DecliningBalance, d("240000000"), mon("2026-01"), 1).Rows()
	if len(rows) != 240 || !rows[0].Amount.Equal(d("1000000")) {
		t.Fatalf("building rows %d first %s", len(rows), rows[0].Amount)
	}
	if got := yearly(rows)[2026]; got != "12000000.00" { // 5% of 240M
		t.Fatalf("building year = %s", got)
	}
}

func TestStopAtDisposal(t *testing.T) {
	stop := mon("2026-06")
	p := CommercialPlan(StraightLine, d("1200"), d("0"), mon("2026-01"), 12, false)
	p.Stop = &stop
	if rows := p.Rows(); len(rows) != 6 || !rows[5].Accumulated.Equal(d("600")) {
		t.Fatalf("rows %d", len(rows))
	}
}

func TestTaxYearStart(t *testing.T) {
	if got := TaxYearStart(mon("2026-03"), 4); got.String() != "2025-04" {
		t.Fatal(got)
	}
	if got := TaxYearStart(mon("2026-04"), 4); got.String() != "2026-04" {
		t.Fatal(got)
	}
}
