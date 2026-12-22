package imports

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

var thousandsDots = regexp.MustCompile(`^-?\d{1,3}(\.\d{3})+$`)

// parseNumber reads an amount or quantity as written in Indonesian and
// English spreadsheets: "1250000", "1,250,000.50", "1.250.000,50",
// "Rp 1.250.000", "(500)" (negative), "12.5" (dot decimal). Empty is zero.
func parseNumber(s string) (decimal.Decimal, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return decimal.Zero, nil
	}
	neg := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg, s = true, s[1:len(s)-1]
	}
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "Rp"), "IDR"))
	s = strings.ReplaceAll(strings.ReplaceAll(s, " ", ""), "\u00a0", "")
	s = strings.TrimSuffix(s, "%")
	dot, comma := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
	switch {
	case dot >= 0 && comma >= 0:
		if comma > dot { // 1.250.000,50
			s = strings.ReplaceAll(s, ".", "")
			s = strings.Replace(s, ",", ".", 1)
		} else { // 1,250,000.50
			s = strings.ReplaceAll(s, ",", "")
		}
	case comma >= 0:
		if strings.Count(s, ",") == 1 && len(s)-comma-1 <= 2 { // 12,5
			s = strings.Replace(s, ",", ".", 1)
		} else { // 1,250,000
			s = strings.ReplaceAll(s, ",", "")
		}
	case dot >= 0 && thousandsDots.MatchString(s) && strings.Count(s, ".") > 1:
		s = strings.ReplaceAll(s, ".", "") // 1.250.000
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, fmt.Errorf("not a number")
	}
	if neg {
		d = d.Neg()
	}
	return d, nil
}

var excelEpoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

var dmyLayouts = []string{"02/01/2006", "2/1/2006", "02-01-2006", "2-1-2006", "02.01.2006", "02/01/06", "2/1/06", "02-01-06"}
var mdyLayouts = []string{"01/02/2006", "1/2/2006", "01-02-2006", "1-2-2006", "01.02.2006", "01/02/06", "1/2/06", "01-02-06"}

var dateLayouts = []string{"2006-01-02", "2006/01/02",
	"02 Jan 2006", "2 Jan 2006", "02-Jan-2006", "2-Jan-2006", "Jan 2, 2006", "02 January 2006", "2 January 2006", "2006-01-02 15:04:05", "2006-01-02T15:04:05Z07:00"}

var idMonths = strings.NewReplacer("Januari", "January", "Februari", "February", "Maret", "March", "Mei", "May", "Juni", "June",
	"Juli", "July", "Agustus", "August", "Oktober", "October", "Desember", "December", "Agu", "Aug", "Okt", "Oct", "Des", "Dec", "Mei", "May")

// parseDate reads numeric dates in the given order ("mdy", else day first
// as usual in Indonesia), ISO dates, a few written-out forms, and Excel date
// serials. Empty is the zero time.
func parseDate(s, order string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil && n > 20000 && n < 80000 {
		return excelEpoch.AddDate(0, 0, int(n)), nil
	}
	s2 := idMonths.Replace(s)
	layouts := append([]string{}, dmyLayouts...)
	if order == "mdy" {
		layouts = append([]string{}, mdyLayouts...)
	}
	for _, l := range append(layouts, dateLayouts...) {
		if t, err := time.Parse(l, s2); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
		}
	}
	return time.Time{}, fmt.Errorf("not a date")
}

// parseBool reads YA/TIDAK, YES/NO, Y/N, TRUE/FALSE, 1/0. Empty is false.
func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "tidak", "no", "n", "false", "0", "t":
		return false, nil
	case "ya", "yes", "y", "true", "1", "iya":
		return true, nil
	}
	return false, fmt.Errorf("not yes/no")
}

var numericDate = regexp.MustCompile(`^(\d{1,2})[/.-](\d{1,2})[/.-](\d{2,4})$`)
var isoDate = regexp.MustCompile(`^\d{4}[-/]\d{1,2}[-/]\d{1,2}([ T].*)?$`)

// dateOrder guesses whether numeric dates are day-first or month-first: a
// first part above 12 means dmy, a second part above 12 means mdy. When every
// date is year-first (ISO) it returns "ymd", which needs no guess. With no
// evidence it returns def.
func dateOrder(values []string, def string) string {
	iso, seen := true, false
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			seen = true
			iso = iso && isoDate.MatchString(v)
		}
	}
	if seen && iso {
		return "ymd"
	}
	for _, v := range values {
		m := numericDate.FindStringSubmatch(strings.TrimSpace(v))
		if m == nil {
			continue
		}
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		if a > 12 {
			return "dmy"
		}
		if b > 12 {
			return "mdy"
		}
	}
	if def == "" {
		return "dmy"
	}
	return def
}
