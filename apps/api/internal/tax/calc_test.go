package tax

import (
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/money"
)

var (
	ppn12 = Rate{Code: "PPN12", Kind: KindPPN, Rate: money.MustParse("12"), OtherBaseNum: 11, OtherBaseDen: 12}
	ppn11 = Rate{Code: "PPN11", Kind: KindPPN, Rate: money.MustParse("11")}
	pph23 = Rate{Code: "PPH23", Kind: KindPPH23, Rate: money.MustParse("2"), IsWithholding: true}
	bm20  = Rate{Code: "PPNBM20", Kind: KindPPNBM, Rate: money.MustParse("20")}
)

func d(s string) money.D { return money.MustParse(s) }

func line(qty, price string, taxes ...Rate) LineInput {
	return LineInput{Qty: d(qty), UnitPrice: d(price), Taxes: taxes}
}

func eq(t *testing.T, name string, got money.D, want string) {
	t.Helper()
	if !got.Equal(d(want)) {
		t.Errorf("%s = %s, want %s", name, got, want)
	}
}

func TestCalculate(t *testing.T) {
	type want struct {
		dpp, other, ppn, ppnbm, total, wht, due, rounding string
	}
	cases := []struct {
		name string
		in   Input
		w    want
	}{
		{"code 04: 11/12 of 12% is 11%", Input{TransactionCode: "04", Lines: []LineInput{line("1", "1000000", ppn12)}},
			want{"1000000", "916666", "110000", "0", "1110000", "0", "1110000", "0"}},
		{"code 01: full 12%", Input{TransactionCode: "01", Lines: []LineInput{line("1", "1000000", ppn12)}},
			want{"1000000", "1000000", "120000", "0", "1120000", "0", "1120000", "0"}},
		{"code 04 odd amount truncates PPN", Input{TransactionCode: "04", Lines: []LineInput{line("3", "33333", ppn12)}},
			// DPP 99999; DPP lain floor(91665.75)=91665; PPN floor(99999×0.11)=floor(10999.89)=10999
			want{"99999", "91665", "10999", "0", "110998", "0", "110998", "0"}},
		{"historical 11%", Input{Lines: []LineInput{line("2", "150000", ppn11)}},
			want{"300000", "300000", "33000", "0", "333000", "0", "333000", "0"}},
		{"exclusive with cents truncates DPP", Input{TransactionCode: "04", Lines: []LineInput{line("1", "10000.75", ppn12)}},
			want{"10000", "9166", "1100", "0", "11100", "0", "11100", "0.75"}},
		{"inclusive code 04", Input{PricesIncludeTax: true, TransactionCode: "04", Lines: []LineInput{line("1", "1110000", ppn12)}},
			want{"1000000", "916666", "110000", "0", "1110000", "0", "1110000", "0"}},
		{"inclusive with truncation difference", Input{PricesIncludeTax: true, TransactionCode: "04", Lines: []LineInput{line("1", "100000", ppn12)}},
			// DPP floor(100000/1.11)=90090; PPN floor(90090×0.11)=floor(9909.9)=9909; total 99999; rounding 1
			want{"90090", "82582", "9909", "0", "99999", "0", "99999", "1"}},
		{"line discount percent and amount", Input{TransactionCode: "04", Lines: []LineInput{
			{Qty: d("10"), UnitPrice: d("100000"), Discount: Discount{Percent: d("10")}, Taxes: []Rate{ppn12}},
			{Qty: d("1"), UnitPrice: d("500000"), Discount: Discount{Amount: d("50000")}, Taxes: []Rate{ppn12}},
		}}, want{"1350000", "1237500", "148500", "0", "1498500", "0", "1498500", "0"}},
		{"document discount split pro rata", Input{TransactionCode: "04", Discount: Discount{Amount: d("100000")}, Lines: []LineInput{
			line("1", "300000", ppn12), line("1", "700000", ppn12),
		}}, want{"900000", "825000", "99000", "0", "999000", "0", "999000", "0"}},
		{"PPh 23 withheld on services", Input{TransactionCode: "04", Lines: []LineInput{line("1", "5000000", ppn12, pph23)}},
			want{"5000000", "4583333", "550000", "0", "5550000", "100000", "5450000", "0"}},
		{"no tax keeps cents", Input{Lines: []LineInput{line("3", "333.33")}},
			want{"999.99", "999.99", "0", "0", "999.99", "0", "999.99", "0"}},
		{"code 07 not collected", Input{TransactionCode: "07", Lines: []LineInput{line("1", "1000000", ppn11)}},
			want{"1000000", "1000000", "110000", "0", "1000000", "0", "1000000", "0"}},
		{"PPnBM on DPP", Input{TransactionCode: "01", Lines: []LineInput{line("1", "1000000", ppn12, bm20)}},
			want{"1000000", "1000000", "120000", "200000", "1320000", "0", "1320000", "0"}},
		{"inclusive PPN and PPnBM", Input{PricesIncludeTax: true, TransactionCode: "01", Lines: []LineInput{line("1", "1320000", ppn12, bm20)}},
			want{"1000000", "1000000", "120000", "200000", "1320000", "0", "1320000", "0"}},
		{"PPh is per document, floored once", Input{Lines: []LineInput{line("1", "150", pph23), line("1", "150", pph23)}},
			// per line 3 each; document floor(300×2%)=6
			want{"300", "300", "0", "0", "300", "6", "294", "0"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := Validate(c.in); err != nil {
				t.Fatal(err)
			}
			r := Calculate(c.in)
			eq(t, "dpp", r.DPP, c.w.dpp)
			eq(t, "other_dpp", r.OtherDPP, c.w.other)
			eq(t, "ppn", r.PPN, c.w.ppn)
			eq(t, "ppnbm", r.PPnBM, c.w.ppnbm)
			eq(t, "total", r.Total, c.w.total)
			eq(t, "withholding", r.Withholding, c.w.wht)
			eq(t, "amount_due", r.AmountDue, c.w.due)
			eq(t, "rounding", r.Rounding, c.w.rounding)
			// Invariant: document totals are the sum of the lines.
			sum := money.Zero
			for _, l := range r.Lines {
				sum = sum.Add(l.Total)
			}
			eq(t, "sum(lines)", sum, r.Total.String())
		})
	}
}

func TestDocDiscountRemainderGoesToLastLine(t *testing.T) {
	// A discount above the subtotal is capped at the subtotal.
	r := Calculate(Input{Discount: Discount{Amount: d("100")}, Lines: []LineInput{line("1", "1"), line("1", "2")}})
	eq(t, "capped", r.Discount, "3")
	eq(t, "capped total", r.Total, "0")
	r = Calculate(Input{Discount: Discount{Amount: d("10")}, Lines: []LineInput{line("1", "10"), line("1", "10"), line("1", "10")}})
	eq(t, "a", r.Lines[0].DocDiscount, "3.33")
	eq(t, "b", r.Lines[1].DocDiscount, "3.33")
	eq(t, "c", r.Lines[2].DocDiscount, "3.34")
	eq(t, "total", r.Total, "20")
}

func TestPerTaxTotals(t *testing.T) {
	r := Calculate(Input{TransactionCode: "04", Lines: []LineInput{line("1", "1000000", ppn12, pph23), line("1", "2000000", ppn12)}})
	if len(r.Taxes) != 2 {
		t.Fatalf("taxes %+v", r.Taxes)
	}
	eq(t, "ppn base", r.Taxes[0].Base, "3000000")
	eq(t, "ppn other base", r.Taxes[0].OtherBase, "2749999") // 916666 + 1833333
	eq(t, "ppn amount", r.Taxes[0].Amount, "330000")
	eq(t, "pph base", r.Taxes[1].Base, "1000000")
	eq(t, "pph amount", r.Taxes[1].Amount, "20000")
	if !r.Taxes[1].IsWithholding {
		t.Fatal("pph should be withholding")
	}
}

func TestValidate(t *testing.T) {
	bad := []Input{
		{TransactionCode: "11"},
		{Discount: Discount{Percent: d("101")}},
		{Lines: []LineInput{line("-1", "1")}},
		{Lines: []LineInput{line("1", "-1")}},
		{Lines: []LineInput{line("1", "1", ppn12, ppn11)}},
	}
	for i, in := range bad {
		if Validate(in) == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
}
