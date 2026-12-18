package coretax

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/shopspring/decimal"
)

// Taxpayer identifies the business issuing the file: the seller on a tax
// invoice file, the withholder on a withholding slip file.
type Taxpayer struct {
	// TIN is the 16-digit NPWP (an individual's NPWP is their NIK).
	TIN string
	// IDTKU is the 22-digit NITKU of the place of business: the NPWP
	// followed by a 6-digit branch number ("000000" for the head office).
	IDTKU string
}

// HeadOfficeIDTKU returns the NITKU of a taxpayer's head office: the NPWP
// followed by "000000".
func HeadOfficeIDTKU(tin string) string { return tin + "000000" }

// FieldError is one problem in the input. Field is a dotted path
// ("invoices.0.buyer.tin"); Code is a snake_case error code that doubles as
// an i18n key.
type FieldError struct {
	Field string `json:"field"`
	Code  string `json:"code"`
}

// ValidationError lists every FieldError found in a file.
type ValidationError struct {
	Errors []FieldError
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Errors))
	for _, f := range e.Errors {
		parts = append(parts, f.Field+": "+f.Code)
	}
	return "coretax: invalid input: " + strings.Join(parts, "; ")
}

// Fields returns the errors as field → code (the first code per field), the
// shape httpjson.Invalid takes.
func (e *ValidationError) Fields() map[string]string {
	m := make(map[string]string, len(e.Errors))
	for _, f := range e.Errors {
		if _, ok := m[f.Field]; !ok {
			m[f.Field] = f.Code
		}
	}
	return m
}

// Has reports whether the error list contains field with code.
func (e *ValidationError) Has(field, code string) bool {
	for _, f := range e.Errors {
		if f.Field == field && f.Code == code {
			return true
		}
	}
	return false
}

type errs struct{ list []FieldError }

func (e *errs) add(field, code string) { e.list = append(e.list, FieldError{field, code}) }

func (e *errs) err() error {
	if len(e.list) == 0 {
		return nil
	}
	return &ValidationError{Errors: e.list}
}

var (
	reTIN   = regexp.MustCompile(`^[0-9]{16}$`)
	reIDTKU = regexp.MustCompile(`^[0-9]{22}$`)
)

func checkTaxpayer(e *errs, prefix string, t Taxpayer) {
	switch {
	case t.TIN == "":
		e.add(prefix+".tin", "required")
	case !reTIN.MatchString(t.TIN):
		e.add(prefix+".tin", "invalid_tin")
	}
	switch {
	case t.IDTKU == "":
		e.add(prefix+".idtku", "required")
	case !reIDTKU.MatchString(t.IDTKU):
		e.add(prefix+".idtku", "invalid_idtku")
	case reTIN.MatchString(t.TIN) && !strings.HasPrefix(t.IDTKU, t.TIN):
		e.add(prefix+".idtku", "idtku_tin_mismatch")
	}
}

var one = decimal.NewFromInt(1)

// num formats a decimal the way DJP's samples and converters write numbers:
// plain, '.' separator, no thousands separators, trailing zeros dropped.
func num(d decimal.Decimal) string {
	if d.IsZero() {
		return "0"
	}
	return d.String() // shopspring never uses an exponent and trims zeros
}

// maxDecimals reports whether d has at most n fraction digits.
func maxDecimals(d decimal.Decimal, n int32) bool { return d.Equal(d.Truncate(n)) }

func isWhole(d decimal.Decimal) bool { return maxDecimals(d, 0) }

// within1 reports whether |a − b| < 1.
func within1(a, b decimal.Decimal) bool { return a.Sub(b).Abs().LessThan(one) }

// encode writes v as an indented XML document with DJP's declaration.
func encode(v any) ([]byte, error) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	enc := xml.NewEncoder(&b)
	enc.Indent("", "\t")
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("coretax: encode: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("coretax: encode: %w", err)
	}
	b.WriteString("\n")
	return []byte(b.String()), nil
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
