// Package tax holds Notulen's Indonesian tax maths and the tax master.
//
// Calculate is a pure function: callers (sales, purchases, the web form via
// POST /tax/calculate) resolve tax ids to Rate values first, with Rates.
//
// # Rounding rules
//
// Amounts on documents are rupiah with two decimals, but every amount that
// reaches the DJP (Coretax e-Faktur XML, e-Bupot) is whole rupiah. Coretax
// truncates, so Notulen truncates too and the invoice uses exactly the
// numbers the XML will carry:
//
//  1. Gross = qty × unit price, rounded half-up to 2 places.
//  2. The line discount (percent or amount) comes off the gross. A document
//     discount is split across lines pro rata to their discounted amount
//     (each share rounded to 2 places, the last line takes the remainder).
//  3. A line that carries PPN or PPnBM gets a DPP (tax base) in whole rupiah:
//     exclusive prices: DPP = floor(net)
//     inclusive prices: DPP = floor(net × 100 / (100 + effective PPN % + PPnBM %))
//     A line without PPN/PPnBM keeps its 2-decimal net as its base.
//  4. Transaction code 04 (DPP nilai lain): DPP nilai lain = floor(DPP × 11/12)
//     (the ratio comes from the tax master; PMK 131/2024). PPN is computed on
//     the exact, untruncated DPP nilai lain and then truncated:
//     PPN = floor(DPP × 12% × 11/12). So Rp1.000.000 gives DPP nilai lain
//     916.666 and PPN 110.000 (an effective 11%), never 109.999.
//     Other codes: PPN = floor(DPP × rate).
//  5. PPnBM = floor(DPP × rate), on the DPP (not the nilai lain).
//  6. PPN is per line; document PPN is the sum of line PPN, so the invoice
//     total and the sum of XML lines always agree.
//  7. Withholding (PPh) is per document, because a withholding slip (bukti
//     potong) carries one base and one amount: base = sum of the DPP of the
//     lines carrying that PPh, amount = floor(base × rate).
//  8. Codes 07 (not collected) and 08 (exempt) still compute PPN for
//     reporting but leave it out of the total.
//  9. Line total = DPP + PPN (if collected) + PPnBM. Document total = sum of
//     line totals. AmountDue = total − withholding. Rounding reports what
//     truncation dropped against the entered prices (informational: the
//     total is what is charged and posted).
package tax

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/money"
)

// Tax kinds.
const (
	KindPPN    = "PPN"
	KindPPNBM  = "PPNBM"
	KindPPH21  = "PPH21"
	KindPPH22  = "PPH22"
	KindPPH23  = "PPH23"
	KindPPH4_2 = "PPH4_2"
	KindPPH15  = "PPH15"
	KindPPH26  = "PPH26"
)

// Kinds lists every tax kind.
var Kinds = []string{KindPPN, KindPPNBM, KindPPH21, KindPPH22, KindPPH23, KindPPH4_2, KindPPH15, KindPPH26}

// IsVAT reports whether kind is added to the price (PPN or PPnBM) rather
// than withheld.
func IsVAT(kind string) bool { return kind == KindPPN || kind == KindPPNBM }

// Rate is a tax as Calculate needs it.
type Rate struct {
	ID            uuid.UUID `json:"id"`
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	Kind          string    `json:"kind"`
	Rate          money.D   `json:"rate"` // percent, e.g. 12
	IsWithholding bool      `json:"is_withholding"`
	// OtherBaseNum/Den is the DPP nilai lain ratio applied under transaction
	// code 04 (11/12 for PPN 12%). Zero means 1/1.
	OtherBaseNum int32 `json:"other_base_num"`
	OtherBaseDen int32 `json:"other_base_den"`
}

func (r Rate) ratio() (num, den decimal.Decimal) {
	if r.OtherBaseNum <= 0 || r.OtherBaseDen <= 0 {
		return decimal.NewFromInt(1), decimal.NewFromInt(1)
	}
	return decimal.NewFromInt32(r.OtherBaseNum), decimal.NewFromInt32(r.OtherBaseDen)
}

// Discount is a percent or an amount (if both are set, percent wins).
type Discount struct {
	Percent money.D `json:"percent"`
	Amount  money.D `json:"amount"`
}

// IsZero reports whether d is no discount.
func (d Discount) IsZero() bool { return d.Percent.IsZero() && d.Amount.IsZero() }

// LineInput is one document line.
type LineInput struct {
	Qty       money.D  `json:"qty"`
	UnitPrice money.D  `json:"unit_price"`
	Discount  Discount `json:"discount"`
	Taxes     []Rate   `json:"taxes"`
}

// Input is a document to calculate.
type Input struct {
	PricesIncludeTax bool        `json:"prices_include_tax"`
	TransactionCode  string      `json:"transaction_code"` // "01".."10"; "" behaves like 01
	Discount         Discount    `json:"discount"`
	Lines            []LineInput `json:"lines"`
}

// TaxAmount is a tax on a line or a document total for one tax.
type TaxAmount struct {
	TaxID         uuid.UUID `json:"tax_id"`
	Code          string    `json:"code"`
	Kind          string    `json:"kind"`
	Rate          money.D   `json:"rate"`
	IsWithholding bool      `json:"is_withholding"`
	Base          money.D   `json:"base"`       // DPP
	OtherBase     money.D   `json:"other_base"` // DPP nilai lain (equals Base unless code 04)
	Amount        money.D   `json:"amount"`
}

// LineResult is the calculation for one line.
type LineResult struct {
	Gross        money.D     `json:"gross"`
	LineDiscount money.D     `json:"line_discount"`
	DocDiscount  money.D     `json:"doc_discount"`
	Net          money.D     `json:"net"` // after discounts, as entered (inclusive or exclusive)
	DPP          money.D     `json:"dpp"`
	OtherDPP     money.D     `json:"other_dpp"`
	PPN          money.D     `json:"ppn"`
	PPnBM        money.D     `json:"ppnbm"`
	Withholding  money.D     `json:"withholding"` // informational per line; the document amount is authoritative
	Total        money.D     `json:"total"`
	Taxes        []TaxAmount `json:"taxes"`
}

// Result is the calculation for a document.
type Result struct {
	Lines           []LineResult `json:"lines"`
	Subtotal        money.D      `json:"subtotal"` // gross − line discounts
	Discount        money.D      `json:"discount"` // document discount
	DPP             money.D      `json:"dpp"`
	OtherDPP        money.D      `json:"other_dpp"`
	PPN             money.D      `json:"ppn"`
	PPnBM           money.D      `json:"ppnbm"`
	Total           money.D      `json:"total"`
	Withholding     money.D      `json:"withholding"`
	AmountDue       money.D      `json:"amount_due"`
	Rounding        money.D      `json:"rounding"`
	PPNNotCollected bool         `json:"ppn_not_collected"`
	Taxes           []TaxAmount  `json:"taxes"` // per tax, in order of first appearance
}

// InputError is a validation error on a field of Input.
type InputError struct{ Field, Code string }

func (e *InputError) Error() string { return fmt.Sprintf("tax: %s: %s", e.Field, e.Code) }

var hundred = money.Hundred

// Validate checks an Input.
func Validate(in Input) error {
	if in.TransactionCode != "" {
		if _, ok := TransactionCodeByCode(in.TransactionCode); !ok {
			return &InputError{"transaction_code", "invalid_transaction_code"}
		}
	}
	if err := validDiscount("discount", in.Discount); err != nil {
		return err
	}
	for i, l := range in.Lines {
		f := fmt.Sprintf("lines.%d.", i)
		if l.Qty.IsNegative() {
			return &InputError{f + "qty", "negative"}
		}
		if l.UnitPrice.IsNegative() {
			return &InputError{f + "unit_price", "negative"}
		}
		if err := validDiscount(f+"discount", l.Discount); err != nil {
			return err
		}
		vat := map[string]bool{}
		for _, t := range l.Taxes {
			if t.Rate.IsNegative() || t.Rate.GreaterThan(hundred) {
				return &InputError{f + "taxes", "invalid_rate"}
			}
			if IsVAT(t.Kind) {
				if vat[t.Kind] {
					return &InputError{f + "taxes", "duplicate_vat"}
				}
				vat[t.Kind] = true
			}
		}
	}
	return nil
}

func validDiscount(f string, d Discount) error {
	if d.Percent.IsNegative() || d.Percent.GreaterThan(hundred) {
		return &InputError{f + ".percent", "invalid_percent"}
	}
	if d.Amount.IsNegative() {
		return &InputError{f + ".amount", "negative"}
	}
	return nil
}

func discountOf(base money.D, d Discount) money.D {
	var v money.D
	if !d.Percent.IsZero() {
		v = money.Round2(money.Pct(base, d.Percent))
	} else {
		v = money.Round2(d.Amount)
	}
	if v.GreaterThan(base) {
		v = base
	}
	if v.IsNegative() {
		v = money.Zero
	}
	return v
}

// Calculate computes a document. It assumes Validate passed.
func Calculate(in Input) Result {
	code04 := in.TransactionCode == "04"
	notCollected := in.TransactionCode == "07" || in.TransactionCode == "08"
	res := Result{Lines: make([]LineResult, len(in.Lines)), PPNNotCollected: notCollected,
		Subtotal: money.Zero, Discount: money.Zero, DPP: money.Zero, OtherDPP: money.Zero, PPN: money.Zero,
		PPnBM: money.Zero, Total: money.Zero, Withholding: money.Zero, Rounding: money.Zero, Taxes: []TaxAmount{}}

	// Steps 1-2: gross, line discount, document discount allocation.
	after := make([]money.D, len(in.Lines))
	for i, l := range in.Lines {
		g := money.Round2(l.Qty.Mul(l.UnitPrice))
		ld := discountOf(g, l.Discount)
		after[i] = g.Sub(ld)
		res.Lines[i] = LineResult{Gross: g, LineDiscount: ld, Taxes: []TaxAmount{}}
		res.Subtotal = res.Subtotal.Add(after[i])
	}
	docDisc := discountOf(res.Subtotal, in.Discount)
	res.Discount = docDisc
	last := -1
	for i := range after {
		if !after[i].IsZero() {
			last = i
		}
	}
	left := docDisc
	for i := range after {
		share := money.Zero
		if !docDisc.IsZero() && !after[i].IsZero() {
			if i == last {
				share = left
			} else {
				share = money.Round2(docDisc.Mul(after[i]).Div(res.Subtotal))
			}
			left = left.Sub(share)
		}
		res.Lines[i].DocDiscount = share
		res.Lines[i].Net = after[i].Sub(share)
	}

	// Steps 3-6: per-line DPP, PPN, PPnBM.
	type acc struct {
		TaxAmount
		order int
	}
	totals := map[string]*acc{}
	keyOf := func(r Rate) string {
		if r.ID != uuid.Nil {
			return r.ID.String()
		}
		return r.Kind + "|" + r.Code + "|" + r.Rate.String()
	}
	expected := money.Zero
	for i, l := range in.Lines {
		lr := &res.Lines[i]
		var ppn, ppnbm *Rate
		for j := range l.Taxes {
			t := &l.Taxes[j]
			switch {
			case t.Kind == KindPPN && !t.IsWithholding:
				ppn = t
			case t.Kind == KindPPNBM && !t.IsWithholding:
				ppnbm = t
			}
		}
		num, den := decimal.NewFromInt(1), decimal.NewFromInt(1)
		if ppn != nil && code04 {
			num, den = ppn.ratio()
		}
		hasVAT := ppn != nil || ppnbm != nil
		dpp := lr.Net
		if hasVAT {
			if in.PricesIncludeTax {
				div := hundred
				if ppn != nil {
					div = div.Add(ppn.Rate.Mul(num).Div(den))
				}
				if ppnbm != nil {
					div = div.Add(ppnbm.Rate)
				}
				dpp = money.Floor0(lr.Net.Mul(hundred).Div(div))
			} else {
				dpp = money.Floor0(lr.Net)
			}
		}
		lr.DPP = dpp
		lr.OtherDPP = dpp
		lr.PPN, lr.PPnBM, lr.Withholding = money.Zero, money.Zero, money.Zero
		if ppn != nil {
			if code04 {
				lr.OtherDPP = money.Floor0(dpp.Mul(num).Div(den))
			}
			// Multiply before dividing so 11/12 stays exact.
			lr.PPN = money.Floor0(dpp.Mul(ppn.Rate).Mul(num).Div(den.Mul(hundred)))
		}
		if ppnbm != nil {
			lr.PPnBM = money.Floor0(money.Pct(dpp, ppnbm.Rate))
		}
		lr.Total = dpp.Add(lr.PPnBM)
		if !notCollected {
			lr.Total = lr.Total.Add(lr.PPN)
		}
		if in.PricesIncludeTax {
			expected = expected.Add(lr.Net)
		} else {
			exp := lr.Net.Add(lr.PPnBM)
			if !notCollected {
				exp = exp.Add(lr.PPN)
			}
			expected = expected.Add(exp)
		}
		for _, t := range l.Taxes {
			ta := TaxAmount{TaxID: t.ID, Code: t.Code, Kind: t.Kind, Rate: t.Rate, IsWithholding: t.IsWithholding || !IsVAT(t.Kind), Base: dpp, OtherBase: dpp}
			switch {
			case ppn != nil && t.Kind == KindPPN && !t.IsWithholding:
				ta.OtherBase, ta.Amount = lr.OtherDPP, lr.PPN
			case ppnbm != nil && t.Kind == KindPPNBM && !t.IsWithholding:
				ta.Amount = lr.PPnBM
			default:
				ta.IsWithholding = true
				ta.Amount = money.Floor0(money.Pct(dpp, t.Rate))
				lr.Withholding = lr.Withholding.Add(ta.Amount)
			}
			lr.Taxes = append(lr.Taxes, ta)
			k := keyOf(t)
			a, ok := totals[k]
			if !ok {
				a = &acc{TaxAmount: TaxAmount{TaxID: t.ID, Code: t.Code, Kind: t.Kind, Rate: t.Rate, IsWithholding: ta.IsWithholding,
					Base: money.Zero, OtherBase: money.Zero, Amount: money.Zero}, order: len(totals)}
				totals[k] = a
			}
			a.Base = a.Base.Add(ta.Base)
			a.OtherBase = a.OtherBase.Add(ta.OtherBase)
			if !ta.IsWithholding {
				a.Amount = a.Amount.Add(ta.Amount)
			}
		}
		res.DPP = res.DPP.Add(lr.DPP)
		res.OtherDPP = res.OtherDPP.Add(lr.OtherDPP)
		res.PPN = res.PPN.Add(lr.PPN)
		res.PPnBM = res.PPnBM.Add(lr.PPnBM)
		res.Total = res.Total.Add(lr.Total)
	}

	// Step 7: withholding per document.
	res.Taxes = make([]TaxAmount, len(totals))
	for _, a := range totals {
		if a.IsWithholding {
			a.Amount = money.Floor0(money.Pct(a.Base, a.Rate))
			res.Withholding = res.Withholding.Add(a.Amount)
		}
		res.Taxes[a.order] = a.TaxAmount
	}
	res.AmountDue = res.Total.Sub(res.Withholding)
	res.Rounding = expected.Sub(res.Total)
	return res
}
