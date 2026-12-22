package statement

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/xuri/excelize/v2"
)

func load(t *testing.T, name string) [][]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	rows, xlsx, err := Read(name, data)
	if err != nil || xlsx {
		t.Fatalf("read %s: %v %v", name, err, xlsx)
	}
	return rows
}

type want struct {
	date, amount, balance, desc string
}

func check(t *testing.T, res Result, ws []want) {
	t.Helper()
	if len(res.Lines) != len(ws) {
		for _, l := range res.Lines {
			t.Logf("%s %s %q", l.Date.Format("2006-01-02"), l.Amount, l.Description)
		}
		t.Fatalf("%s: %d lines, want %d", res.Format, len(res.Lines), len(ws))
	}
	for i, w := range ws {
		l := res.Lines[i]
		if got := l.Date.Format("2006-01-02"); got != w.date {
			t.Errorf("line %d date %s want %s", i, got, w.date)
		}
		if !l.Amount.Equal(decimal.RequireFromString(w.amount)) {
			t.Errorf("line %d amount %s want %s", i, l.Amount, w.amount)
		}
		if w.balance != "" && (l.Balance == nil || !l.Balance.Equal(decimal.RequireFromString(w.balance))) {
			t.Errorf("line %d balance %v want %s", i, l.Balance, w.balance)
		}
		if w.desc != "" && l.Description != w.desc {
			t.Errorf("line %d desc %q want %q", i, l.Description, w.desc)
		}
		if len(l.Hash) != 64 {
			t.Errorf("line %d hash %q", i, l.Hash)
		}
	}
}

func TestBCA(t *testing.T) {
	rows := load(t, "bca.csv")
	if f := Detect(rows); f != "bca" {
		t.Fatalf("detect %q", f)
	}
	res, err := Parse(rows, "auto", nil, Options{Year: 2020})
	if err != nil {
		t.Fatal(err)
	}
	check(t, res, []want{
		{"2026-12-01", "15800000", "65800000", ""},
		{"2026-12-03", "-7500000", "58300000", "TRSF E-BANKING DB 0312/FTSCY/WS95031 SEWA KANTOR DESEMBER"},
		{"2026-12-05", "-10000", "58290000", "BIAYA ADM"},
		{"2026-12-05", "-10000", "58280000", "BIAYA ADM"},
		{"2026-12-31", "12345.67", "58292345.67", "BUNGA"},
	})
	if res.Lines[2].Hash == res.Lines[3].Hash {
		t.Fatal("same-day fees must hash differently (balance differs)")
	}
	if res.Skipped == 0 {
		t.Fatal("pending and footer rows should be skipped")
	}
}

func TestBRI(t *testing.T) {
	rows := load(t, "bri.csv")
	res, err := Parse(rows, "auto", nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Format != "bri" {
		t.Fatalf("format %s", res.Format)
	}
	check(t, res, []want{
		{"2026-12-02", "2250000", "12250000", "TRANSFER DARI PT ANGIN SEGAR"},
		{"2026-12-04", "-1125500", "11124500", ""},
		{"2026-12-29", "-12500", "11112000", ""},
	})
	if res.Lines[0].Reference != "8888001" {
		t.Fatalf("ref %q", res.Lines[0].Reference)
	}
}

func TestMandiri(t *testing.T) {
	res, err := Parse(load(t, "mandiri.csv"), "mandiri", nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	check(t, res, []want{
		{"2026-12-07", "3300000", "", "SKN MASUK DARI CV MAJU JAYA BILL/2026/12/0003"},
		{"2026-12-09", "-450000", "", ""},
		{"2026-12-15", "-1000000.50", "", ""},
	})
	if Detect(load(t, "mandiri.csv")) != "mandiri" {
		t.Fatal("detect mandiri")
	}
}

func TestMandiriKopra(t *testing.T) {
	rows := load(t, "mandiri_kopra.csv")
	if f := Detect(rows); f != "mandiri_kopra" {
		t.Fatalf("detect %q", f)
	}
	res, err := Parse(rows, "auto", nil, Options{Year: 2020})
	if err != nil {
		t.Fatal(err)
	}
	check(t, res, []want{
		{"2026-12-01", "-1250000", "8750000.06", "20261201BMRIIDJA010O0000000001 CENAIDJA/BUDI CONTOH REIMB-2026-11-0199102"},
		{"2026-12-01", "2330000", "11080000.06", "PT CONTOH SEJAHTERA - 014 Trf Inw CN BANK CENTRAL ASIA Invoice Okt10106"},
		{"2026-12-01", "-13000.50", "11066999.56", "Biaya Adm 10106"},
		{"2026-12-04", "-10500", "11056499.56", ""},
	})
	if res.Skipped != 0 {
		t.Fatalf("skipped %d", res.Skipped)
	}
}

func TestParseDateDropsOnlyTheTime(t *testing.T) {
	for in, want := range map[string]string{
		"01 December 2026 12:58:33": "2026-12-01",
		"1 Desember 2026 08:15":     "2026-12-01",
		"31 August 2026 00:00:00":   "2026-08-31",
		"17 Agustus 2026":           "2026-08-17",
		"01/12/26 08:15:01":         "2026-12-01",
		"2026-12-01T10:00:00+07:00": "2026-12-01",
		"02 Okt 2026 09:00 WIB":     "2026-10-02",
	} {
		got, err := ParseDate(in, "", 2020, false)
		if err != nil || got.Format("2006-01-02") != want {
			t.Errorf("%q = %v, %v; want %s", in, got, err, want)
		}
	}
}

func TestBNI(t *testing.T) {
	rows := load(t, "bni.csv")
	if Detect(rows) != "bni" {
		t.Fatalf("detect %q", Detect(rows))
	}
	res, err := Parse(rows, "auto", nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	check(t, res, []want{
		{"2026-12-10", "4400000", "24400000", "TRF DARI PT SUMBER AIR"},
		{"2026-12-11", "-275000", "24125000", ""},
	})
}

func TestGenericMapperIndonesianNumbers(t *testing.T) {
	rows := load(t, "generic_id.csv")
	m := Mapping{Date: "Tgl", Description: "Keterangan", Amount: "Mutasi", Balance: "Saldo", DateFormat: "DD-MM-YYYY", DecimalSep: ","}
	res, err := Parse(rows, "custom", &m, Options{})
	if err != nil {
		t.Fatal(err)
	}
	check(t, res, []want{{"2026-12-01", "1500000", "11500000", "Setoran tunai"}, {"2026-12-02", "-250000.50", "11249999.50", ""}})
	// Auto falls back to generic headers and guesses the separator.
	res, err = Parse(rows, "auto", nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Format != "generic" {
		t.Fatalf("format %s", res.Format)
	}
	check(t, res, []want{{"2026-12-01", "1500000", "11500000", ""}, {"2026-12-02", "-250000.50", "", ""}})
}

func TestGenericMapperEnglishNumbersByColumnNumber(t *testing.T) {
	rows := load(t, "generic_en.csv")
	m := Mapping{Date: "1", Description: "2", Debit: "3", Credit: "4", Balance: "5", DateFormat: "YYYY-MM-DD", DecimalSep: ".", HeaderRow: 1}
	res, err := Parse(rows, "custom", &m, Options{})
	if err != nil {
		t.Fatal(err)
	}
	check(t, res, []want{{"2026-12-01", "1234567.89", "2234567.89", "Client payment INV/2026/12/0001"}, {"2026-12-02", "-5000", "2229567.89", ""}})
}

func TestXLSX(t *testing.T) {
	f := excelize.NewFile()
	sh := f.GetSheetName(0)
	_ = f.SetSheetRow(sh, "A1", &[]any{"LAPORAN MUTASI REKENING"})
	_ = f.SetSheetRow(sh, "A3", &[]any{"Tanggal", "Uraian Transaksi", "Teller", "Debet", "Kredit", "Saldo"})
	_ = f.SetSheetRow(sh, "A4", &[]any{46359, "TRANSFER MASUK", "1", 0, 2500000.5, 12500000.5}) // 2026-12-03 as a serial
	_ = f.SetSheetRow(sh, "A5", &[]any{"04/12/26", "BIAYA ADMIN", "2", "12.500,00", "", "12.488.000,50"})
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	rows, xlsx, err := Read("mutasi.xlsx", buf.Bytes())
	if err != nil || !xlsx {
		t.Fatal(err)
	}
	res, err := Parse(rows, "auto", nil, Options{XLSX: true})
	if err != nil {
		t.Fatal(err)
	}
	check(t, res, []want{{"2026-12-03", "2500000.50", "12500000.50", "TRANSFER MASUK"}, {"2026-12-04", "-12500", "12488000.50", ""}})
}

func TestParseAmount(t *testing.T) {
	cases := []struct {
		in   string
		dec  byte
		want string
	}{
		{"1.234.567,89", 0, "1234567.89"},
		{"1,234,567.89", 0, "1234567.89"},
		{"1234567.89", 0, "1234567.89"},
		{"1.500", 0, "1500"},
		{"1,500", 0, "1500"},
		{"1.500", '.', "1.5"},
		{"-250.000,50", ',', "-250000.5"},
		{"(1,000.00)", 0, "-1000"},
		{"15,800,000.00 CR", 0, "15800000"},
		{"7.500.000,00 DB", 0, "-7500000"},
		{"10,000.00DB", 0, "-10000"},
		{"Rp 2.000", 0, "2000"},
		{"1.000-", 0, "-1000"},
		{"12,5", 0, "12.5"},
	}
	for _, c := range cases {
		got, err := ParseAmount(c.in, c.dec, false)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if !got.Equal(decimal.RequireFromString(c.want)) {
			t.Errorf("%q: got %s want %s", c.in, got, c.want)
		}
	}
	for _, bad := range []string{"", "abc", "1.2.3,4,5", "PEND"} {
		if _, err := ParseAmount(bad, 0, false); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}

func TestParseDate(t *testing.T) {
	cases := []struct{ in, format, want string }{
		{"01/12/2026", "", "2026-12-01"},
		{"1/2/2026", "", "2026-02-01"},
		{"2026-12-31", "", "2026-12-31"},
		{"05 Des 2026", "", "2026-12-05"},
		{"17 Agu 2026", "", "2026-08-17"},
		{"02/12/26 08:15:01", "DD/MM/YY", "2026-12-02"},
		{"'01/12", "", "2026-12-01"},
		{"12-31-2026", "MM-DD-YYYY", "2026-12-31"},
	}
	for _, c := range cases {
		got, err := ParseDate(c.in, c.format, 2026, false)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got.Format("2006-01-02") != c.want {
			t.Errorf("%q: %s want %s", c.in, got.Format("2006-01-02"), c.want)
		}
	}
	if _, err := ParseDate("PEND", "", 2026, false); err == nil {
		t.Error("PEND should fail")
	}
}

func TestDedupeHashStable(t *testing.T) {
	rows := load(t, "bca.csv")
	a, _ := Parse(rows, "bca", nil, Options{})
	b, _ := Parse(rows, "bca", nil, Options{})
	for i := range a.Lines {
		if a.Lines[i].Hash != b.Lines[i].Hash {
			t.Fatal("hash not stable")
		}
	}
	// Identical rows without a balance still get distinct, stable hashes.
	dup := [][]string{{"Tgl", "Keterangan", "Mutasi"}, {"01/12/2026", "FEE", "-1000"}, {"01/12/2026", "FEE", "-1000"}}
	m := Mapping{Date: "Tgl", Description: "Keterangan", Amount: "Mutasi"}
	r, err := Parse(dup, "custom", &m, Options{})
	if err != nil || len(r.Lines) != 2 || r.Lines[0].Hash == r.Lines[1].Hash {
		t.Fatalf("dup: %v %+v", err, r)
	}
}
