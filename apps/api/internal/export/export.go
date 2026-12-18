// Package export renders a tabular Report to JSON, XLSX, CSV and PDF. Every
// module that offers a downloadable list or report builds a *Report and
// calls Respond; the format comes from ?format=json|xlsx|csv|pdf.
//
// Cell values are typed by their column: money and number cells hold a
// decimal.Decimal, text cells a string, date cells a time.Time (or
// datex.Date). A nil value is a blank cell. Amounts never pass through
// float64: XLSX cells are written from the decimal's string form.
package export

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
)

// ColType is how a column's values are formatted.
type ColType string

const (
	Money  ColType = "money"  // decimal, 2 places, thousands separators
	Number ColType = "number" // decimal, as many places as needed
	Text   ColType = "text"
	Date   ColType = "date"
)

// Column describes one column.
type Column struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Type  ColType `json:"type"`
	// Width is a relative width hint (text columns default to 3, others 1.4).
	Width float64 `json:"-"`
}

// Row kinds. The web app uses them for styling; renderers only look at
// Indent and Bold.
const (
	KindSection  = "section"
	KindGroup    = "group"
	KindAccount  = "account"
	KindLine     = "line"
	KindSubtotal = "subtotal"
	KindTotal    = "total"
	KindBlank    = "blank"
)

// Row is one row of a report.
type Row struct {
	Kind      string     `json:"kind,omitempty"`
	Indent    int        `json:"indent,omitempty"`
	Bold      bool       `json:"bold,omitempty"`
	AccountID *uuid.UUID `json:"account_id,omitempty"`
	// Values has one entry per column.
	Values []any `json:"values"`
}

// MarshalJSON writes money as fixed 2-place strings, numbers as decimal
// strings and dates as YYYY-MM-DD.
func (r Row) MarshalJSON() ([]byte, error) {
	vals := make([]any, len(r.Values))
	for i, v := range r.Values {
		vals[i] = jsonValue(v)
	}
	type alias Row
	a := alias(r)
	a.Values = vals
	return json.Marshal(a)
}

func jsonValue(v any) any {
	switch x := v.(type) {
	case decimal.Decimal:
		return x.StringFixed(2)
	case *decimal.Decimal:
		if x == nil {
			return nil
		}
		return x.StringFixed(2)
	case time.Time:
		return x.Format(datex.Layout)
	case datex.Date:
		return x.Format(datex.Layout)
	}
	return v
}

// Report is a rendered-agnostic table with a title block.
type Report struct {
	// Kind is a stable id like "balance_sheet".
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Business string `json:"business"`
	// Period is the human period line, e.g. "Per 31 Desember 2026".
	Period string `json:"period"`
	// Subtitle defaults to Business · Period.
	Subtitle  string   `json:"subtitle"`
	Lang      string   `json:"lang"`
	Columns   []Column `json:"columns"`
	Rows      []Row    `json:"rows"`
	Totals    []Row    `json:"totals"`
	Footer    string   `json:"footer,omitempty"`
	Landscape bool     `json:"-"`
	// FileName is the download name without extension, e.g. "Neraca_2026-12-31".
	FileName    string         `json:"file_name"`
	GeneratedAt time.Time      `json:"generated_at"`
	Meta        map[string]any `json:"meta,omitempty"`
}

// Add appends a row.
func (r *Report) Add(row Row) { r.Rows = append(r.Rows, row) }

// SubtitleText returns Subtitle or "Business · Period".
func (r *Report) SubtitleText() string {
	if r.Subtitle != "" {
		return r.Subtitle
	}
	parts := []string{}
	for _, p := range []string{r.Business, r.Period} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " · ")
}

// Formats.
const (
	JSON = "json"
	XLSX = "xlsx"
	CSV  = "csv"
	PDF  = "pdf"
)

// ContentTypes per format.
var ContentTypes = map[string]string{
	JSON: "application/json",
	XLSX: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	CSV:  "text/csv; charset=utf-8",
	PDF:  "application/pdf",
}

// FormatFrom reads ?format=, defaulting to json.
func FormatFrom(r *http.Request) (string, error) {
	f := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if f == "" {
		return JSON, nil
	}
	if _, ok := ContentTypes[f]; !ok {
		return "", httpjson.Invalid(map[string]string{"format": "invalid_format"})
	}
	return f, nil
}

// Render writes rep in format to w.
func Render(w io.Writer, format string, rep *Report) error {
	switch format {
	case JSON:
		return json.NewEncoder(w).Encode(rep)
	case XLSX:
		return WriteXLSX(w, rep)
	case CSV:
		return WriteCSV(w, rep)
	case PDF:
		return WritePDF(w, rep)
	}
	return fmt.Errorf("export: unknown format %q", format)
}

// Respond renders rep in the request's ?format and sets the download headers.
// JSON responses are plain (no attachment header).
func Respond(w http.ResponseWriter, r *http.Request, rep *Report) error {
	format, err := FormatFrom(r)
	if err != nil {
		return err
	}
	if rep.GeneratedAt.IsZero() {
		rep.GeneratedAt = time.Now().UTC()
	}
	if format == JSON {
		httpjson.OK(w, rep)
		return nil
	}
	var buf bytes.Buffer
	if err := Render(&buf, format, rep); err != nil {
		return err
	}
	w.Header().Set("Content-Type", ContentTypes[format])
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.%s"`, SafeFileName(rep.FileName), format))
	w.Header().Set("Content-Length", fmt.Sprint(buf.Len()))
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(buf.Bytes())
	return err
}

// SafeFileName keeps letters, digits, '-', '_' and '.'; spaces become '_'.
func SafeFileName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		case r == ' ' || r == '/':
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "report"
	}
	return b.String()
}

// asDecimal returns the decimal in v, if any.
func asDecimal(v any) (decimal.Decimal, bool) {
	switch x := v.(type) {
	case decimal.Decimal:
		return x, true
	case *decimal.Decimal:
		if x != nil {
			return *x, true
		}
	}
	return decimal.Decimal{}, false
}

func asTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		return x, true
	case datex.Date:
		return x.Time, true
	case *time.Time:
		if x != nil {
			return *x, true
		}
	}
	return time.Time{}, false
}

// plain formats a value without thousands separators (CSV).
func plain(c Column, v any) string {
	if v == nil {
		return ""
	}
	if d, ok := asDecimal(v); ok {
		if c.Type == Number {
			return d.String()
		}
		return d.StringFixed(2)
	}
	if t, ok := asTime(v); ok {
		return t.Format(datex.Layout)
	}
	return fmt.Sprint(v)
}

// FormatAmount formats d with grouping for lang: id 1.234.567,89 and en
// 1,234,567.89. Negative amounts are shown in parentheses.
func FormatAmount(d decimal.Decimal, places int32, lang string) string {
	neg := d.IsNegative()
	s := d.Abs().StringFixed(places)
	intPart, frac := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, frac = s[:i], s[i+1:]
	}
	thou, dec := ".", ","
	if lang == "en" {
		thou, dec = ",", "."
	}
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteString(thou)
		}
		b.WriteRune(c)
	}
	if frac != "" {
		b.WriteString(dec)
		b.WriteString(frac)
	}
	if neg {
		return "(" + b.String() + ")"
	}
	return b.String()
}

// display formats a value for PDF.
func display(c Column, v any, lang string) string {
	if v == nil {
		return ""
	}
	if d, ok := asDecimal(v); ok {
		if c.Type == Number {
			return FormatAmount(d, max(0, -d.Exponent()), lang)
		}
		return FormatAmount(d, 2, lang)
	}
	if t, ok := asTime(v); ok {
		return t.Format("02/01/2006")
	}
	return fmt.Sprint(v)
}
