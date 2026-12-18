// Package money holds the decimal helpers for rupiah amounts. Amounts are
// stored as numeric(20,2) and never pass through float64.
package money

import (
	"github.com/shopspring/decimal"
)

// D is a shorthand alias.
type D = decimal.Decimal

var (
	Zero    = decimal.Zero
	Hundred = decimal.NewFromInt(100)
)

// Parse parses a string amount, e.g. "1500000.50".
func Parse(s string) (D, error) { return decimal.NewFromString(s) }

// MustParse panics on bad input; for tests and constants only.
func MustParse(s string) D { return decimal.RequireFromString(s) }

// Round2 rounds half away from zero to two places, the rule for rupiah
// amounts on documents.
func Round2(d D) D { return d.Round(2) }

// RoundIDR rounds to whole rupiah (DJP tax amounts are whole rupiah).
func RoundIDR(d D) D { return d.Round(0) }

// Floor0 rounds down to whole rupiah. Coretax truncates DPP and PPN.
func Floor0(d D) D { return d.Floor() }

// Pct returns base * rate / 100, unrounded.
func Pct(base, rate D) D { return base.Mul(rate).Div(Hundred) }

// Sum adds amounts.
func Sum(ds ...D) D {
	s := Zero
	for _, d := range ds {
		s = s.Add(d)
	}
	return s
}
