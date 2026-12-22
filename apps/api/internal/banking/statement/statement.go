// Package statement parses bank statement exports (CSV and XLSX) from
// Indonesian internet banking into signed lines. It is pure: no database.
//
// Each bank layout is a Profile: header synonyms per field, a date format and
// a decimal separator. Parse finds the header row itself (exports start with
// account and period lines and end with totals), reads every row below it
// whose date parses, and skips the rest. A Mapping describes any other
// layout (the generic column mapper).
//
// Amounts: money in is positive, money out negative. A layout gives either
// one amount column (signed, or with a CR/DB suffix or a separate D/K
// column) or separate debit and credit columns. Numbers are read in either
// Indonesian ("1.234.567,89") or English ("1,234,567.89") style.
package statement

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"
	"github.com/xuri/excelize/v2"
)

// Line is one parsed statement line.
type Line struct {
	Row         int              `json:"row"` // 1-based row in the file
	Date        time.Time        `json:"date"`
	Description string           `json:"description"`
	Reference   string           `json:"reference,omitempty"`
	Amount      decimal.Decimal  `json:"amount"`
	Balance     *decimal.Decimal `json:"balance,omitempty"`
	Hash        string           `json:"hash"`
}

// Result is a parsed file.
type Result struct {
	Format    string `json:"format"`
	HeaderRow int    `json:"header_row"` // 1-based
	Lines     []Line `json:"lines"`
	Skipped   int    `json:"skipped"`
}

// Mapping describes the columns of a layout. Column references are header
// texts (case-insensitive, several synonyms separated by "|") or 1-based
// column numbers ("3").
type Mapping struct {
	Date        string `json:"date"`
	Description string `json:"description"`
	Reference   string `json:"reference,omitempty"`
	// Either Amount (optionally with DC, a column holding CR/DB, C/D or K/D)
	// or Debit and Credit.
	Amount  string `json:"amount,omitempty"`
	DC      string `json:"dc,omitempty"`
	Debit   string `json:"debit,omitempty"`
	Credit  string `json:"credit,omitempty"`
	Balance string `json:"balance,omitempty"`
	// DateFormat uses DD, MM, MMM, YY and YYYY tokens, e.g. "DD/MM/YYYY". ""
	// tries the common formats.
	DateFormat string `json:"date_format,omitempty"`
	// DecimalSep is "," (1.234,56) or "." (1,234.56); "" guesses per value.
	DecimalSep string `json:"decimal_sep,omitempty"`
	// HeaderRow is the 1-based header row; 0 finds it.
	HeaderRow int `json:"header_row,omitempty"`
	// NegateAmount flips the sign of a single amount column (exports that
	// show money out as positive with no marker).
	NegateAmount bool `json:"negate_amount,omitempty"`
}

// Profiles are the built-in bank layouts, keyed by format name. They follow
// the commonly seen internet-banking CSV/XLSX exports.
var Profiles = map[string]Mapping{
	"bca": {Date: "tanggal transaksi|tanggal", Description: "keterangan", Reference: "cabang",
		Amount: "jumlah", DC: "db/cr|cr/db|d/k", Balance: "saldo", DecimalSep: "."},
	"bri": {Date: "tanggal|tgl transaksi|tanggal transaksi", Description: "uraian transaksi|uraian|keterangan", Reference: "teller|no. referensi",
		Debit: "debet|debit", Credit: "kredit|credit", Balance: "saldo", DateFormat: "DD/MM/YY", DecimalSep: "."},
	"mandiri": {Date: "date|tanggal|posting date", Description: "description|keterangan|remark", Reference: "reference no.|reference no|no. referensi",
		Debit: "debit|debet", Credit: "credit|kredit", Balance: "balance|saldo", DateFormat: "DD/MM/YYYY", DecimalSep: ","},
	// Mandiri's corporate channel: semicolons, "01 December 2026 12:58:33".
	"mandiri_kopra": {Date: "postdate", Description: "remarks", Debit: "debit amount", Credit: "credit amount",
		Balance: "close balance", DecimalSep: "."},
	"bni": {Date: "post date|tanggal transaksi|tgl. transaksi", Description: "description|uraian|uraian transaksi", Reference: "journal no.|journal no|no. jurnal",
		Amount: "amount|nominal", DC: "db/cr|d/k|tipe", Balance: "balance|saldo", DateFormat: "DD/MM/YYYY", DecimalSep: "."},
}

// Formats lists the accepted format names in detection order.
var Formats = []string{"bca", "bri", "mandiri", "mandiri_kopra", "bni"}

// generic is used by "auto" when no bank profile matches.
var generic = Mapping{
	Date:        "tanggal|tanggal transaksi|tgl|tgl. transaksi|date|transaction date|post date|posting date|value date",
	Description: "keterangan|uraian|uraian transaksi|description|details|narrative|remark|remarks|transaction details",
	Reference:   "reference|reference no.|ref|no. referensi|referensi",
	Debit:       "debet|debit|withdrawal|withdrawals|keluar|money out",
	Credit:      "kredit|credit|deposit|deposits|masuk|money in",
	Amount:      "amount|jumlah|nominal|mutasi",
	DC:          "db/cr|cr/db|d/k|dc|type|tipe",
	Balance:     "saldo|balance|running balance",
}

// ErrNoHeader is returned when no header row is found.
var ErrNoHeader = errors.New("statement: header row not found")

// ReadCSV reads a CSV export (delimiter , ; tab or |, UTF-8 or Latin-1).
func ReadCSV(data []byte) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		runes := make([]rune, len(data))
		for i, b := range data {
			runes[i] = rune(b)
		}
		data = []byte(string(runes))
	}
	sample := string(data)
	if len(sample) > 4096 {
		sample = sample[:4096]
	}
	delim, best := ',', -1
	for _, d := range []rune{',', ';', '\t', '|'} {
		if n := strings.Count(sample, string(d)); n > best {
			delim, best = d, n
		}
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	var rows [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("statement: csv: %w", err)
		}
		rows = append(rows, rec)
	}
	return rows, nil
}

// ReadXLSX reads the first sheet of an XLSX file with raw cell values
// (numbers unformatted, dates as serial numbers).
func ReadXLSX(data []byte) ([][]string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("statement: xlsx: %w", err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, errors.New("statement: xlsx has no sheets")
	}
	return f.GetRows(sheets[0], excelize.Options{RawCellValue: true})
}

// Read reads rows from a file by its name (".xlsx" or anything else as CSV).
func Read(fileName string, data []byte) (rows [][]string, xlsx bool, err error) {
	if strings.HasSuffix(strings.ToLower(fileName), ".xlsx") || bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		rows, err = ReadXLSX(data)
		return rows, true, err
	}
	rows, err = ReadCSV(data)
	return rows, false, err
}

// Options tune Parse.
type Options struct {
	// XLSX means plain numeric cells are machine numbers ("1500000.5") and
	// date cells may be Excel serial numbers.
	XLSX bool
	// Year is used for dates without a year when the file has no period
	// line; 0 means the current year.
	Year int
}

func norm(s string) string {
	s = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "'")))
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimRight(s, ":")
}

// colIndex resolves a column reference against header.
func colIndex(ref string, header []string) int {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return -1
	}
	if n, err := strconv.Atoi(ref); err == nil {
		if n >= 1 && (header == nil || n <= len(header)) {
			return n - 1
		}
		return -1
	}
	for _, syn := range strings.Split(ref, "|") {
		syn = norm(syn)
		for i, h := range header {
			if norm(h) == syn {
				return i
			}
		}
	}
	return -1
}

type cols struct{ date, desc, ref, amount, dc, debit, credit, balance int }

func resolve(m Mapping, header []string) (cols, int) {
	c := cols{colIndex(m.Date, header), colIndex(m.Description, header), colIndex(m.Reference, header),
		colIndex(m.Amount, header), colIndex(m.DC, header), colIndex(m.Debit, header), colIndex(m.Credit, header), colIndex(m.Balance, header)}
	score := 0
	for _, v := range []int{c.date, c.desc, c.ref, c.amount, c.dc, c.debit, c.credit, c.balance} {
		if v >= 0 {
			score++
		}
	}
	return c, score
}

func (c cols) valid() bool {
	return c.date >= 0 && c.desc >= 0 && (c.amount >= 0 || (c.debit >= 0 && c.credit >= 0))
}

// findHeader returns the first row (within the first 60) where m resolves.
func findHeader(m Mapping, rows [][]string) (int, cols, int) {
	if m.HeaderRow > 0 {
		if m.HeaderRow > len(rows) {
			return -1, cols{}, 0
		}
		c, s := resolve(m, rows[m.HeaderRow-1])
		if !c.valid() {
			// Numeric references can work without a header.
			return -1, cols{}, 0
		}
		return m.HeaderRow - 1, c, s
	}
	for i := 0; i < len(rows) && i < 60; i++ {
		c, s := resolve(m, rows[i])
		if c.valid() {
			return i, c, s
		}
	}
	return -1, cols{}, 0
}

var yearRe = regexp.MustCompile(`\d{4}|\d{1,2}[/.\- ][^/.\- ]+[/.\- ]\d{2}`)

var periodRe = regexp.MustCompile(`(\d{1,2})[/-](\d{1,2})[/-](\d{4})`)

// yearHint looks for a full date in the lines above the header (the period
// line), so day/month-only dates get the right year.
func yearHint(rows [][]string, header int, def int) (int, time.Month) {
	for i := 0; i < header && i < len(rows); i++ {
		line := strings.Join(rows[i], " ")
		if m := periodRe.FindAllStringSubmatch(line, -1); len(m) > 0 {
			last := m[len(m)-1]
			y, _ := strconv.Atoi(last[3])
			mo, _ := strconv.Atoi(last[2])
			return y, time.Month(mo)
		}
	}
	return def, 0
}

// Detect returns the bank format whose header matches rows best, or "".
func Detect(rows [][]string) string {
	best, bestScore, bestRow := "", 0, 1<<30
	for _, f := range Formats {
		i, _, s := findHeader(Profiles[f], rows)
		if i < 0 {
			continue
		}
		if s > bestScore || (s == bestScore && i < bestRow) {
			best, bestScore, bestRow = f, s, i
		}
	}
	return best
}

// Parse parses rows. format is a key of Profiles, "auto" (detect, falling
// back to generic headers) or "custom" (use m).
func Parse(rows [][]string, format string, m *Mapping, opt Options) (Result, error) {
	res := Result{Format: format}
	var mp Mapping
	switch format {
	case "custom":
		if m == nil {
			return res, errors.New("statement: custom format needs a mapping")
		}
		mp = *m
	case "auto", "":
		if f := Detect(rows); f != "" {
			res.Format, mp = f, Profiles[f]
		} else {
			res.Format, mp = "generic", generic
			if m != nil {
				mp.DateFormat, mp.DecimalSep = m.DateFormat, m.DecimalSep
			}
		}
	default:
		p, ok := Profiles[format]
		if !ok {
			return res, fmt.Errorf("statement: unknown format %q", format)
		}
		mp = p
	}
	hdr, c, _ := findHeader(mp, rows)
	start := hdr + 1
	if hdr < 0 {
		// A custom mapping with column numbers may have no header row.
		if format == "custom" {
			c, _ = resolve(mp, nil)
			if !c.valid() {
				return res, ErrNoHeader
			}
			hdr, start = -1, 0
			if mp.HeaderRow > 0 {
				start = mp.HeaderRow
			}
		} else {
			return res, ErrNoHeader
		}
	}
	res.HeaderRow = hdr + 1
	year := opt.Year
	if year == 0 {
		year = time.Now().Year()
	}
	year, endMonth := yearHint(rows, max(hdr, 0), year)
	dec := byte(0)
	if mp.DecimalSep != "" {
		dec = mp.DecimalSep[0]
	}
	cell := func(row []string, i int) string {
		if i < 0 || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(row[i]), "'"))
	}
	seen := map[string]int{}
	for r := start; r < len(rows); r++ {
		row := rows[r]
		ds := cell(row, c.date)
		date, err := ParseDate(ds, mp.DateFormat, year, opt.XLSX)
		if err != nil {
			res.Skipped++
			continue
		}
		if endMonth != 0 && !hasYear(ds, mp.DateFormat) && date.Month() > endMonth {
			// A period that crosses the new year: December lines of a
			// statement ending in January belong to the previous year.
			date = date.AddDate(-1, 0, 0)
		}
		var amt decimal.Decimal
		if c.amount >= 0 {
			v, err := ParseAmount(cell(row, c.amount), dec, opt.XLSX)
			if err != nil {
				res.Skipped++
				continue
			}
			if mp.NegateAmount {
				v = v.Neg()
			}
			if c.dc >= 0 {
				switch dcSign(cell(row, c.dc)) {
				case -1:
					v = v.Abs().Neg()
				case 1:
					v = v.Abs()
				}
			}
			amt = v
		} else {
			ds, cs := cell(row, c.debit), cell(row, c.credit)
			if ds == "" && cs == "" {
				res.Skipped++
				continue
			}
			d, err1 := parseOpt(ds, dec, opt.XLSX)
			cr, err2 := parseOpt(cs, dec, opt.XLSX)
			if err1 != nil || err2 != nil {
				res.Skipped++
				continue
			}
			amt = cr.Abs().Sub(d.Abs())
		}
		amt = amt.Round(2)
		if amt.IsZero() {
			res.Skipped++
			continue
		}
		l := Line{Row: r + 1, Date: date, Description: strings.Join(strings.Fields(cell(row, c.desc)), " "), Amount: amt}
		if c.ref >= 0 {
			l.Reference = cell(row, c.ref)
		}
		if c.balance >= 0 {
			if b, err := ParseAmount(cell(row, c.balance), dec, opt.XLSX); err == nil {
				b = b.Round(2)
				l.Balance = &b
			}
		}
		base := baseHash(l)
		n := seen[base]
		seen[base] = n + 1
		l.Hash = finalHash(base, n)
		res.Lines = append(res.Lines, l)
	}
	return res, nil
}

func parseOpt(s string, dec byte, xlsx bool) (decimal.Decimal, error) {
	if strings.TrimSpace(s) == "" || strings.TrimSpace(s) == "-" {
		return decimal.Zero, nil
	}
	return ParseAmount(s, dec, xlsx)
}

func dcSign(s string) int {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "CR", "C", "K", "KR", "KREDIT", "CREDIT", "+", "IN", "MASUK":
		return 1
	case "DB", "DR", "D", "DEBET", "DEBIT", "-", "OUT", "KELUAR":
		return -1
	}
	return 0
}

// HashOf is the dedupe hash of a line: date, amount, normalised description
// and balance. Identical lines in one file get an occurrence suffix.
func baseHash(l Line) string {
	bal := ""
	if l.Balance != nil {
		bal = l.Balance.StringFixed(2)
	}
	return l.Date.Format("2006-01-02") + "|" + l.Amount.StringFixed(2) + "|" + strings.ToUpper(strings.Join(strings.Fields(l.Description), " ")) + "|" + bal
}

func finalHash(base string, n int) string {
	if n > 0 {
		base += "#" + strconv.Itoa(n)
	}
	sum := sha256.Sum256([]byte(base))
	return hex.EncodeToString(sum[:])
}

// ParseAmount reads an amount in Indonesian or English style: "1.234.567,89",
// "1,234,567.89", "1234567.89", "-1.000", "(1,000.00)", "Rp 1.000", with an
// optional CR/DB (or C/D/K) suffix that sets the sign. dec is the decimal
// separator ('.' or ','), or 0 to guess. In xlsx mode a plain machine number
// is read as is.
func ParseAmount(s string, dec byte, xlsx bool) (decimal.Decimal, error) {
	orig := s
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return decimal.Zero, fmt.Errorf("statement: empty amount")
	}
	sign := 1
	for _, suf := range []struct {
		s    string
		sign int
	}{{"CR", 1}, {"DB", -1}, {"DR", -1}, {"K", 1}, {"D", -1}, {"C", 1}} {
		if strings.HasSuffix(s, suf.s) && len(s) > len(suf.s) {
			rest := strings.TrimSpace(s[:len(s)-len(suf.s)])
			if rest != "" && (rest[len(rest)-1] >= '0' && rest[len(rest)-1] <= '9' || rest[len(rest)-1] == ')') {
				s, sign = rest, suf.sign
				break
			}
		}
	}
	for _, p := range []string{"IDR", "RP.", "RP"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, p))
	}
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s, sign = s[1:len(s)-1], -sign
	}
	if strings.HasPrefix(s, "-") {
		s, sign = strings.TrimSpace(s[1:]), -sign
	} else if strings.HasSuffix(s, "-") {
		s, sign = strings.TrimSpace(s[:len(s)-1]), -sign
	} else if strings.HasPrefix(s, "+") {
		s = strings.TrimSpace(s[1:])
	}
	s = strings.NewReplacer(" ", "", "\u00a0", "").Replace(s)
	if s == "" {
		return decimal.Zero, fmt.Errorf("statement: invalid amount %q", orig)
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r == '.' || r == ',') {
			return decimal.Zero, fmt.Errorf("statement: invalid amount %q", orig)
		}
	}
	if xlsx && strings.Count(s, ",") == 0 && strings.Count(s, ".") <= 1 {
		d, err := decimal.NewFromString(s)
		if err != nil {
			return d, fmt.Errorf("statement: invalid amount %q", orig)
		}
		return d.Mul(decimal.NewFromInt(int64(sign))), nil
	}
	if dec == 0 || strings.Count(s, string(dec)) > 1 || (strings.Contains(s, ".") && strings.Contains(s, ",")) {
		dec = guessDecimal(s)
	}
	thou := ","
	if dec == ',' {
		thou = "."
	}
	if strings.Count(s, string(dec)) > 1 {
		return decimal.Zero, fmt.Errorf("statement: invalid amount %q", orig)
	}
	s = strings.ReplaceAll(s, thou, "")
	if dec == ',' {
		s = strings.Replace(s, ",", ".", 1)
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return d, fmt.Errorf("statement: invalid amount %q", orig)
	}
	return d.Mul(decimal.NewFromInt(int64(sign))), nil
}

// guessDecimal picks the decimal separator of s: with both '.' and ',' the
// last one; with one kind that appears once and is followed by 1, 2 or 4+
// digits, that one; otherwise (e.g. "1.500" or "1,500,000") neither, which
// reads as thousands.
func guessDecimal(s string) byte {
	ld, lc := strings.LastIndexByte(s, '.'), strings.LastIndexByte(s, ',')
	switch {
	case ld >= 0 && lc >= 0:
		if ld > lc {
			return '.'
		}
		return ','
	case ld >= 0:
		if strings.Count(s, ".") == 1 && len(s)-ld-1 != 3 {
			return '.'
		}
		return ','
	case lc >= 0:
		if strings.Count(s, ",") == 1 && len(s)-lc-1 != 3 {
			return ','
		}
		return '.'
	}
	return '.'
}

var idMonths = strings.NewReplacer(
	"januari", "Jan", "februari", "Feb", "maret", "Mar", "april", "Apr", "juni", "Jun", "juli", "Jul",
	"agustus", "Aug", "september", "Sep", "oktober", "Oct", "november", "Nov", "desember", "Dec",
	"peb", "Feb", "mei", "May", "agu", "Aug", "agt", "Aug", "okt", "Oct", "nop", "Nov", "des", "Dec",
)

// timeRe matches a time after a date, and whatever follows it.
var timeRe = regexp.MustCompile(`[T\s]\s*\d{1,2}:\d{2}.*$`)

// Layout converts DD/MM/YYYY style tokens to a Go layout.
func Layout(f string) string {
	r := strings.NewReplacer("YYYY", "2006", "YY", "06", "MMM", "Jan", "MM", "01", "DD", "02", "M", "1", "D", "2")
	return r.Replace(strings.ToUpper(f))
}

var autoLayouts = []string{"02/01/2006", "2/1/2006", "02-01-2006", "2006-01-02", "02/01/06", "2/1/06", "02-01-06",
	"02 Jan 2006", "2 Jan 2006", "02-Jan-2006", "02-Jan-06", "02 Jan 06", "2006/01/02", "02.01.2006",
	"02 January 2006", "2 January 2006",
	"02/01", "2/1", "02-01", "02 Jan", "2 Jan"}

func hasYear(s, format string) bool {
	if format != "" {
		return strings.Contains(strings.ToUpper(format), "YY")
	}
	return yearRe.MatchString(s)
}

// ParseDate reads a date in format (DD/MM/YYYY tokens) or, with "", any of
// the common layouts. A time part after the date is ignored. Dates without a
// year ("01/12") get year. In xlsx mode an Excel serial number is accepted.
func ParseDate(s, format string, year int, xlsx bool) (time.Time, error) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "'"))
	if s == "" {
		return time.Time{}, errors.New("statement: empty date")
	}
	if xlsx {
		if f, err := strconv.ParseFloat(s, 64); err == nil && f > 20000 && f < 80000 {
			base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
			return base.AddDate(0, 0, int(f)), nil
		}
	}
	// Drop a trailing time ("01/12/26 08:15:01", "2026-12-01T10:00:00").
	if i := timeRe.FindStringIndex(s); i != nil {
		s = strings.TrimSpace(s[:i[0]])
	}
	s = idMonths.Replace(strings.ToLower(s))
	s = titleMonth(s)
	layouts := autoLayouts
	if format != "" {
		layouts = []string{Layout(format)}
	}
	for _, l := range layouts {
		t, err := time.Parse(l, s)
		if err != nil {
			continue
		}
		if !strings.Contains(l, "06") {
			t = time.Date(year, t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		}
		return t, nil
	}
	return time.Time{}, fmt.Errorf("statement: invalid date %q", s)
}

// titleMonth makes "01 jan 2026" read "01 Jan 2026" for time.Parse.
func titleMonth(s string) string {
	b := []byte(s)
	for i := 0; i+2 < len(b); i++ {
		if b[i] >= 'a' && b[i] <= 'z' && (i == 0 || !isLetter(b[i-1])) {
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
