package export_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/xuri/excelize/v2"

	"github.com/kugie-app/notulen/apps/api/internal/export"
)

func sample() *export.Report {
	d := decimal.RequireFromString
	rep := &export.Report{
		Kind: "sample", Title: "Neraca", Business: "Usaha Uji — Ünïcode", Period: "Per 31 Desember 2026", Lang: "id",
		FileName: "Neraca_2026-12-31", Footer: "Dibuat dengan Notulen · notulen.id",
		Columns: []export.Column{{Key: "account", Label: "Akun", Type: export.Text}, {Key: "date", Label: "Tanggal", Type: export.Date}, {Key: "amount", Label: "Jumlah", Type: export.Money}},
	}
	rep.Add(export.Row{Kind: export.KindSection, Bold: true, Values: []any{"Aset lancar", nil, nil}})
	for i := 0; i < 120; i++ {
		rep.Add(export.Row{Kind: export.KindAccount, Indent: 1, Values: []any{"1-1001 Kas dengan nama akun yang sangat panjang sekali untuk diuji pemotongannya", time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), d("1234567.5")}})
	}
	rep.Add(export.Row{Kind: export.KindAccount, Indent: 1, Values: []any{"Akumulasi penyusutan", nil, d("-250000")}})
	rep.Totals = []export.Row{{Kind: export.KindTotal, Values: []any{"Total", nil, d("148148100")}}}
	return rep
}

func TestFormatAmount(t *testing.T) {
	d := decimal.RequireFromString
	cases := []struct{ in, lang, want string }{
		{"1234567.5", "id", "1.234.567,50"},
		{"1234567.5", "en", "1,234,567.50"},
		{"-250000", "id", "(250.000,00)"},
		{"0", "id", "0,00"},
		{"999", "en", "999.00"},
	}
	for _, c := range cases {
		if got := export.FormatAmount(d(c.in), 2, c.lang); got != c.want {
			t.Errorf("FormatAmount(%s,%s) = %s, want %s", c.in, c.lang, got, c.want)
		}
	}
}

func TestXLSX(t *testing.T) {
	var buf bytes.Buffer
	if err := export.WriteXLSX(&buf, sample()); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := f.GetCellValue("Neraca", "A2"); got != "Neraca" {
		t.Fatalf("title cell %q", got)
	}
	if got, _ := f.GetCellValue("Neraca", "A5"); got != "Akun" {
		t.Fatalf("header cell %q", got)
	}
	raw, _ := f.GetCellValue("Neraca", "C7", excelize.Options{RawCellValue: true})
	if raw != "1234567.5" {
		t.Fatalf("raw money cell %q", raw)
	}
	if typ, _ := f.GetCellType("Neraca", "C7"); typ != excelize.CellTypeUnset && typ != excelize.CellTypeNumber {
		t.Fatalf("money cell type %v", typ)
	}
	if got, _ := f.GetCellValue("Neraca", "C7"); got != "1,234,567.50" {
		t.Fatalf("formatted money cell %q", got)
	}
}

func TestCSV(t *testing.T) {
	var buf bytes.Buffer
	if err := export.WriteCSV(&buf, sample()); err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	if !strings.HasPrefix(s, "\ufeffAkun,Tanggal,Jumlah\n") {
		t.Fatalf("csv head %q", s[:40])
	}
	if !strings.Contains(s, ",2026-12-31,1234567.50\n") || !strings.Contains(s, "Total,,148148100.00") {
		t.Fatalf("csv body missing values")
	}
}

func TestPDF(t *testing.T) {
	var buf bytes.Buffer
	if err := export.WritePDF(&buf, sample()); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte("%PDF")) || buf.Len() < 2000 {
		t.Fatalf("not a pdf (%d bytes)", buf.Len())
	}
	// Empty report renders too.
	buf.Reset()
	rep := sample()
	rep.Rows, rep.Totals = nil, nil
	if err := export.WritePDF(&buf, rep); err != nil {
		t.Fatal(err)
	}
}

func TestJSONRow(t *testing.T) {
	b, _ := json.Marshal(export.Row{Values: []any{"x", decimal.RequireFromString("10"), time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), nil}})
	if string(b) != `{"values":["x","10.00","2026-01-02",null]}` {
		t.Fatalf("row json %s", b)
	}
}
