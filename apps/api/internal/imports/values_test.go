package imports

import "testing"

func TestParseNumber(t *testing.T) {
	for in, want := range map[string]string{"": "0", "1250000": "1250000", "1,250,000.50": "1250000.5", "1.250.000,50": "1250000.5",
		"Rp 1.250.000": "1250000", "(500)": "-500", "12.5": "12.5", "12,5": "12.5", "3,000,000": "3000000", "121,000": "121000"} {
		got, err := parseNumber(in)
		if err != nil || got.String() != want {
			t.Errorf("parseNumber(%q) = %s, %v; want %s", in, got, err, want)
		}
	}
	if _, err := parseNumber("abc"); err == nil {
		t.Error("abc parsed")
	}
}

func TestParseDate(t *testing.T) {
	cases := []struct{ in, order, want string }{
		{"31/12/2025", "", "2025-12-31"}, {"04/05/2026", "dmy", "2026-05-04"}, {"04/05/2026", "mdy", "2026-04-05"},
		{"05-19-25", "mdy", "2025-05-19"}, {"2026-01-15", "", "2026-01-15"}, {"46023", "", "2026-01-01"}, {"5 Agustus 2026", "", "2026-08-05"},
	}
	for _, c := range cases {
		got, err := parseDate(c.in, c.order)
		if err != nil || got.Format("2006-01-02") != c.want {
			t.Errorf("parseDate(%q, %q) = %v, %v; want %s", c.in, c.order, got, err, c.want)
		}
	}
	if dateOrder([]string{"04/21/2026"}, "") != "mdy" || dateOrder([]string{"21/04/2026"}, "mdy") != "dmy" || dateOrder([]string{"01/02/2026"}, "") != "dmy" {
		t.Error("dateOrder")
	}
	if dateOrder([]string{"2026-01-02", "2026-12-19", ""}, "dmy") != "ymd" || dateOrder([]string{"2026-01-02", "13/01/2026"}, "") != "dmy" {
		t.Error("dateOrder iso")
	}
	if d, err := parseDate("2026-01-02", "ymd"); err != nil || d.Month() != 1 || d.Day() != 2 {
		t.Errorf("iso date = %v %v", d, err)
	}
}

func TestCellRefAndHeaders(t *testing.T) {
	if CellRef(0, 5) != "A5" || CellRef(27, 2) != "AB2" {
		t.Fatal(CellRef(27, 2))
	}
	if normHeader("  ITEM:WAREHOUSE NAME ") != "item:warehouse name" || normHeader("Saldo  Awal*") != "saldo awal" {
		t.Fatal("normHeader")
	}
	if c, ok := letterCol("C"); !ok || c != 2 {
		t.Fatal("letterCol")
	}
}
