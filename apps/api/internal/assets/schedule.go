package assets

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/money"
)

// Month is a calendar month, stored as the first day at midnight UTC and
// written to JSON as "YYYY-MM".
type Month struct{ time.Time }

// MonthOf returns the month containing t.
func MonthOf(t time.Time) Month {
	return Month{time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)}
}

// ParseMonth parses "YYYY-MM".
func ParseMonth(s string) (Month, error) {
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return Month{}, fmt.Errorf("invalid month %q", s)
	}
	return Month{t}, nil
}

// Add returns the month n months later.
func (m Month) Add(n int) Month { return Month{m.AddDate(0, n, 0)} }

// Since returns the number of months from o to m (m - o).
func (m Month) Since(o Month) int {
	return (m.Year()-o.Year())*12 + int(m.Month()) - int(o.Month())
}

// End is the last day of the month, the date depreciation is posted on.
func (m Month) End() time.Time { return m.AddDate(0, 1, -1) }

func (m Month) String() string { return m.Format("2006-01") }

func (m Month) MarshalJSON() ([]byte, error) { return json.Marshal(m.String()) }

func (m *Month) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := ParseMonth(s)
	if err != nil {
		return err
	}
	*m = v
	return nil
}

// Row is one month of a depreciation schedule.
type Row struct {
	Month       Month           `json:"month"`
	Amount      decimal.Decimal `json:"amount"`
	Accumulated decimal.Decimal `json:"accumulated"`
	BookValue   decimal.Decimal `json:"book_value"`
}

// Plan describes one depreciation book of one asset. It is the single engine
// behind both the commercial and the fiscal book.
type Plan struct {
	Cost     money.D
	Residual money.D
	Start    Month // first month depreciated (a full month is taken)
	Months   int   // useful life in months
	// Declining balance: each segment (a year of life, or a tax year) takes
	// book value at the segment start × AnnualRate × months in segment / 12.
	// The last segment of the life takes whatever is left down to Residual.
	Declining  bool
	AnnualRate money.D // a fraction, e.g. 0.5
	SwitchToSL bool    // switch to straight line once that gives more
	// SegmentStart returns the first month of the segment containing m.
	SegmentStart func(m Month) Month
	// Existing assets: OpeningAccum was already depreciated through
	// OpeningThrough; the schedule continues from the month after.
	OpeningAccum   money.D
	OpeningThrough *Month
	// Stop cuts the schedule after this month (disposal).
	Stop *Month
}

// Rows computes the month-by-month schedule. Amounts are rounded to cents;
// any rounding drift is absorbed by the last month (of the life, or of a
// declining-balance segment), so the total is exactly the depreciable amount.
func (p Plan) Rows() []Row {
	if p.Months <= 0 {
		return nil
	}
	end := p.Start.Add(p.Months - 1)
	first := p.Start
	accum := p.OpeningAccum
	if p.OpeningThrough != nil && !p.OpeningThrough.Before(p.Start.Time) {
		first = p.OpeningThrough.Add(1)
	}
	remaining := p.Cost.Sub(p.Residual).Sub(accum)
	if first.After(end.Time) || !remaining.IsPositive() {
		return nil
	}
	var amounts []money.D
	if !p.Declining && p.SegmentStart == nil {
		amounts = spread(remaining, end.Since(first)+1)
	} else if !p.Declining {
		// Straight line by segment (fiscal garis lurus by tax year): each
		// segment takes its exact pro-rata share, then spreads it by month.
		left := remaining
		for m := first; !m.After(end.Time); {
			n, next := segmentLen(m, end, p.SegmentStart)
			amt := left
			if !next.After(end.Time) {
				amt = money.Round2(left.Mul(decimal.NewFromInt(int64(n))).Div(decimal.NewFromInt(int64(end.Since(m) + 1))))
			}
			amounts = append(amounts, spread(amt, n)...)
			left = left.Sub(amt)
			m = next
		}
	} else {
		seg := p.SegmentStart
		if seg == nil {
			seg = lifeYears(p.Start)
		}
		bv := p.Cost.Sub(accum)
		switched := false
		for m := first; !m.After(end.Time); {
			n, next := segmentLen(m, end, seg)
			left := bv.Sub(p.Residual)
			var amt money.D
			if next.After(end.Time) {
				amt = left
			} else {
				nm := decimal.NewFromInt(int64(n))
				ddb := money.Round2(bv.Mul(p.AnnualRate).Mul(nm).Div(decimal.NewFromInt(12)))
				amt = ddb
				if p.SwitchToSL {
					sl := money.Round2(left.Mul(nm).Div(decimal.NewFromInt(int64(end.Since(m) + 1))))
					if switched || sl.GreaterThan(ddb) {
						switched = true
						amt = sl
					}
				}
				if amt.GreaterThan(left) {
					amt = left
				}
			}
			if amt.IsNegative() {
				amt = money.Zero
			}
			amounts = append(amounts, spread(amt, n)...)
			bv = bv.Sub(amt)
			m = next
		}
	}
	rows := make([]Row, 0, len(amounts))
	for i, a := range amounts {
		m := first.Add(i)
		if p.Stop != nil && m.After(p.Stop.Time) {
			break
		}
		accum = accum.Add(a)
		rows = append(rows, Row{Month: m, Amount: a, Accumulated: accum, BookValue: p.Cost.Sub(accum)})
	}
	return rows
}

// segmentLen counts the months from m to the end of its segment (capped at
// end) and returns the month after.
func segmentLen(m, end Month, seg func(Month) Month) (int, Month) {
	n, next := 0, m
	for !next.After(end.Time) && seg(next).Equal(seg(m).Time) {
		n++
		next = next.Add(1)
	}
	return n, next
}

// spread splits total over n months in equal cent amounts, the last month
// taking the rounding difference.
func spread(total money.D, n int) []money.D {
	if n <= 0 {
		return nil
	}
	out := make([]money.D, n)
	each := money.Round2(total.Div(decimal.NewFromInt(int64(n))))
	sum := money.Zero
	for i := 0; i < n-1; i++ {
		out[i] = each
		sum = sum.Add(each)
	}
	out[n-1] = total.Sub(sum)
	return out
}

// lifeYears segments by year of life counted from start.
func lifeYears(start Month) func(Month) Month {
	return func(m Month) Month { return start.Add(m.Since(start) / 12 * 12) }
}

// taxYears segments by tax year (tahun pajak) beginning in fyStart (1-12).
func taxYears(fyStart int) func(Month) Month {
	if fyStart < 1 || fyStart > 12 {
		fyStart = 1
	}
	return func(m Month) Month { return TaxYearStart(m, fyStart) }
}

// TaxYearStart returns the first month of the tax year containing m.
func TaxYearStart(m Month, fyStart int) Month {
	y := m.Year()
	if int(m.Month()) < fyStart {
		y--
	}
	return Month{time.Date(y, time.Month(fyStart), 1, 0, 0, 0, 0, time.UTC)}
}

// Commercial methods.
const (
	StraightLine     = "straight_line"
	DecliningBalance = "declining_balance" // double declining (200%)
	NoDepreciation   = "none"
)

// CommercialPlan builds the commercial-book plan. Declining balance is double
// declining: an annual rate of 2 / useful life in years, applied to the book
// value at the start of each year of life, optionally switching to straight
// line when that gives the larger charge.
func CommercialPlan(method string, cost, residual money.D, start Month, lifeMonths int, switchToSL bool) Plan {
	p := Plan{Cost: cost, Residual: residual, Start: start, Months: lifeMonths}
	switch method {
	case NoDepreciation:
		p.Months = 0
	case DecliningBalance:
		if lifeMonths > 0 {
			p.Declining = true
			p.AnnualRate = decimal.NewFromInt(24).Div(decimal.NewFromInt(int64(lifeMonths)))
			p.SwitchToSL = switchToSL
			p.SegmentStart = lifeYears(start)
		}
	}
	return p
}

// FiscalGroup is a depreciation group under UU PPh pasal 11 (as amended by
// UU HPP) and PMK 72/2023 (Lampiran I).
type FiscalGroup struct {
	Key           string  `json:"key"`
	Label         string  `json:"label"`
	LabelEn       string  `json:"label_en"`
	Years         int     `json:"years"`
	StraightRate  money.D `json:"straight_line_rate"`     // % per year, garis lurus
	DecliningRate money.D `json:"declining_balance_rate"` // % per year, saldo menurun; zero for buildings
	Building      bool    `json:"building"`
	Depreciable   bool    `json:"depreciable"`
}

// FiscalGroups are the tax depreciation groups.
//
// Source: UU No. 7 Tahun 1983 tentang Pajak Penghasilan pasal 11 ayat (1),
// (2), (6) as amended by UU No. 7 Tahun 2021 (HPP), and PMK No. 72 Tahun 2023
// tentang Penyusutan Harta Berwujud dan/atau Amortisasi Harta Tak Berwujud:
//
//	Bukan bangunan  Kelompok 1   4 tahun  garis lurus 25%    saldo menurun 50%
//	                Kelompok 2   8 tahun              12,5%                 25%
//	                Kelompok 3  16 tahun              6,25%                12,5%
//	                Kelompok 4  20 tahun              5%                    10%
//	Bangunan        Permanen    20 tahun              5%     (garis lurus only)
//	                Tidak permanen 10 tahun           10%    (garis lurus only)
//
// Land (tanah) is not depreciated (pasal 11 ayat (1): harta berwujud kecuali
// tanah). Depreciation starts in the month the expenditure is made (pasal 11
// ayat (3)). Under saldo menurun the remaining book value is depreciated in
// full at the end of the useful life (pasal 11 ayat (2)). PMK 72/2023 pasal 6
// lets a taxpayer use the actual (longer) life of a permanent building after
// notifying DJP; that option is not modelled yet. Rates verified against the
// PMK 72/2023 text and DJP's PMK 72/2023 FAQ (pajak.go.id), December 2026.
var FiscalGroups = []FiscalGroup{
	{"bangunan_permanen", "Bangunan permanen", "Permanent building", 20, decimal.NewFromInt(5), money.Zero, true, true},
	{"bangunan_tidak_permanen", "Bangunan tidak permanen", "Non-permanent building", 10, decimal.NewFromInt(10), money.Zero, true, true},
	{"kelompok_1", "Kelompok 1", "Group 1", 4, decimal.NewFromInt(25), decimal.NewFromInt(50), false, true},
	{"kelompok_2", "Kelompok 2", "Group 2", 8, decimal.RequireFromString("12.5"), decimal.NewFromInt(25), false, true},
	{"kelompok_3", "Kelompok 3", "Group 3", 16, decimal.RequireFromString("6.25"), decimal.RequireFromString("12.5"), false, true},
	{"kelompok_4", "Kelompok 4", "Group 4", 20, decimal.NewFromInt(5), decimal.NewFromInt(10), false, true},
	{"tanah", "Tanah", "Land", 0, money.Zero, money.Zero, false, false},
}

// Fiscal returns the group for key.
func Fiscal(key string) (FiscalGroup, bool) {
	for _, g := range FiscalGroups {
		if g.Key == key {
			return g, true
		}
	}
	return FiscalGroup{}, false
}

// FiscalPlan builds the fiscal-book plan. Garis lurus spreads cost evenly over
// the group's life; saldo menurun applies the group rate to the book value at
// the start of each tax year (pro rata by months in a partial year), and the
// tax year in which the life ends takes the remaining book value. Residual
// value is ignored for tax.
func FiscalPlan(group, method string, cost money.D, start Month, fyStart int) Plan {
	g, ok := Fiscal(group)
	p := Plan{Cost: cost, Residual: money.Zero, Start: start}
	if !ok || !g.Depreciable {
		return p
	}
	p.Months = g.Years * 12
	p.SegmentStart = taxYears(fyStart)
	if method == DecliningBalance && !g.Building {
		p.Declining = true
		p.AnnualRate = g.DecliningRate.Div(money.Hundred)
	}
	return p
}

// Sum adds the amounts of rows.
func Sum(rows []Row) money.D {
	s := money.Zero
	for _, r := range rows {
		s = s.Add(r.Amount)
	}
	return s
}
