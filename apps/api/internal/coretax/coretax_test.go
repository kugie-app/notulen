package coretax

import (
	"bytes"
	"encoding/xml"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata")

// Synthetic businesses. The NPWPs only pass format checks.
var (
	seller = Taxpayer{TIN: "0010000000000001", IDTKU: "0010000000000001000000"}
	buyerB = Buyer{TIN: "0020000000000002", IDTKU: "0020000000000002000001", Name: "PT Bumi & Langit <Cabang>",
		Address: `Jl. Contoh No. 1, "Gedung A"`, Email: "faktur@bumilangit.test"}
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func date(s string) datex.Date {
	v, err := datex.Parse(s)
	if err != nil {
		panic(err)
	}
	return v
}

func ppn12() tax.Rate {
	return tax.Rate{Code: "PPN12", Name: "PPN 12%", Kind: tax.KindPPN, Rate: d("12"), OtherBaseNum: 11, OtherBaseDen: 12}
}

// calcLines runs internal/tax on one-tax lines and maps them with LineFromCalc.
func calcLines(t *testing.T, code string, incl bool, in []struct {
	kind             ItemKind
	name, unit       string
	qty, price, disc string
	taxes            []tax.Rate
}) []Line {
	t.Helper()
	ti := tax.Input{PricesIncludeTax: incl, TransactionCode: code}
	for _, l := range in {
		ti.Lines = append(ti.Lines, tax.LineInput{Qty: d(l.qty), UnitPrice: d(l.price),
			Discount: tax.Discount{Amount: d(l.disc), Percent: decimal.Zero}, Taxes: l.taxes})
	}
	if err := tax.Validate(ti); err != nil {
		t.Fatal(err)
	}
	res := tax.Calculate(ti)
	var out []Line
	for i, l := range in {
		out = append(out, LineFromCalc(l.kind, "", l.name, l.unit, d(l.qty), d(l.price), incl, res.Lines[i]))
	}
	return out
}

type lineIn = struct {
	kind             ItemKind
	name, unit       string
	qty, price, disc string
	taxes            []tax.Rate
}

func sampleInvoices(t *testing.T) []Invoice {
	t.Helper()
	ppn := ppn12()
	ppnbm := tax.Rate{Code: "PPNBM20", Kind: tax.KindPPNBM, Rate: d("20")}
	return []Invoice{
		{ // 01, luxury goods at full 12% plus PPnBM, and a service line
			Date: date("2026-11-03"), TrxCode: "01", RefDesc: "INV/2026/11/0001", Buyer: buyerB,
			Lines: []Line{
				{Kind: Goods, Code: "000000", Name: "Jam tangan <Edisi \"Emas\"> & kotak", Unit: UnitPiece,
					Price: d("15000000"), Qty: d("2"), TotalDiscount: d("500000"), TaxBase: d("29500000"), OtherTaxBase: d("29500000"),
					VATRate: d("12"), VAT: d("3540000"), STLGRate: d("20"), STLG: d("5900000")},
			},
		},
		{ // 04, DPP nilai lain 11/12, inclusive prices, computed by internal/tax
			Date: date("2026-11-15"), TrxCode: "04", RefDesc: "INV/2026/11/0002", Buyer: buyerB,
			Lines: calcLines(t, "04", true, []lineIn{
				{Services, "Jasa konsultasi pajak", UnitHour, "12.5", "1120000", "0", []tax.Rate{ppn}},
				{Goods, "Kertas A4 80gsm", UnitBox, "3", "55555.55", "1000", []tax.Rate{ppn}},
			}),
		},
		{ // 07, VAT not collected with a facility, exclusive prices
			Date: date("2026-11-20"), TrxCode: "07", AddInfo: "TD.00501", FacilityStamp: "TD.01101",
			CustomDoc: "KB-0001/2026", CustomDocMonthYear: "112026", RefDesc: "INV/2026/11/0003", Buyer: buyerB,
			Lines: calcLines(t, "07", false, []lineIn{
				{Goods, "Suku cadang mesin", UnitUnit, "4", "2500000.50", "0", []tax.Rate{ppn}},
			}),
		},
		{ // 04, buyer without NPWP (NIK), with PPnBM computed by internal/tax
			Date: date("2026-11-28"), TrxCode: "04", RefDesc: "INV/2026/11/0004",
			Buyer: Buyer{Document: DocNationalID, DocumentNumber: "3171000000000009", Name: "Budi Santoso", Address: "Bandung"},
			Lines: calcLines(t, "04", false, []lineIn{
				{Goods, "Sepeda listrik", UnitUnit, "1", "9999999.99", "0", []tax.Rate{ppn, ppnbm}},
			}),
		},
	}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from golden file:\n%s", name, got)
	}
}

// xsdValidate runs xmllint when it exists.
func xsdValidate(t *testing.T, xsd string, doc []byte) {
	t.Helper()
	bin, err := exec.LookPath("xmllint")
	if err != nil {
		t.Skip("xmllint not installed")
	}
	f := filepath.Join(t.TempDir(), "doc.xml")
	if err := os.WriteFile(f, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, "--noout", "--schema", filepath.Join("testdata", xsd), f).CombinedOutput()
	if err != nil {
		t.Fatalf("xmllint: %v\n%s", err, out)
	}
}

func TestTaxInvoicesXMLGolden(t *testing.T) {
	invs := sampleInvoices(t)
	out, err := TaxInvoicesXML(seller, invs)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "faktur_keluaran.golden.xml", out)
	xsdValidate(t, "TaxInvoice.notulen.xsd", out)
}

func TestOfficialSampleValidatesAgainstNotulenSchema(t *testing.T) {
	b, err := os.ReadFile("testdata/djp_sample_faktur_pk_v1.4.xml")
	if err != nil {
		t.Fatal(err)
	}
	xsdValidate(t, "TaxInvoice.notulen.xsd", b)
}

// elementPaths lists every element path in document order, once each.
func elementPaths(t *testing.T, b []byte) []string {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(b))
	var stack, out []string
	seen := map[string]bool{}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch v := tok.(type) {
		case xml.StartElement:
			stack = append(stack, v.Name.Local)
			p := strings.Join(stack, "/")
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
	return out
}

// The structure (element names, nesting and order) must match DJP's sample.
func TestTaxInvoiceStructureMatchesDJPSample(t *testing.T) {
	sample, err := os.ReadFile("testdata/djp_sample_faktur_pk_v1.4.xml")
	if err != nil {
		t.Fatal(err)
	}
	out, err := TaxInvoicesXML(seller, sampleInvoices(t)[:1])
	if err != nil {
		t.Fatal(err)
	}
	want, got := elementPaths(t, sample), elementPaths(t, out)
	if strings.Join(want, "\n") != strings.Join(got, "\n") {
		t.Fatalf("structure differs\nwant:\n%s\n\ngot:\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}

func TestEscaping(t *testing.T) {
	out, err := TaxInvoicesXML(seller, sampleInvoices(t)[:1])
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		"<BuyerName>PT Bumi &amp; Langit &lt;Cabang&gt;</BuyerName>",
		"<Name>Jam tangan &lt;Edisi &#34;Emas&#34;&gt; &amp; kotak</Name>",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s", want)
		}
	}
	// Round-trip: the parsed value is the original.
	var v xTaxInvoiceBulk
	if err := xml.Unmarshal(out, &v); err != nil {
		t.Fatal(err)
	}
	if got := v.Invoices[0].BuyerName; got != buyerB.Name {
		t.Errorf("BuyerName round-trip = %q", got)
	}
}

func TestNumberAndDateFormat(t *testing.T) {
	for in, want := range map[string]string{
		"15000":       "15000",
		"15000.00":    "15000",
		"2.50":        "2.5",
		"0.25":        "0.25",
		"0":           "0",
		"0.00":        "0",
		"12345678901": "12345678901",
		"1e3":         "1000",
		"1234567.89":  "1234567.89",
	} {
		if got := num(d(in)); got != want {
			t.Errorf("num(%s) = %s, want %s", in, got, want)
		}
	}
	out, err := TaxInvoicesXML(seller, sampleInvoices(t)[:1])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte("<TaxInvoiceDate>2026-11-03</TaxInvoiceDate>")) {
		t.Error("date not YYYY-MM-DD")
	}
	if bytes.Contains(out, []byte(",")) && !bytes.Contains(out, []byte("Jl. Contoh No. 1,")) {
		t.Error("unexpected comma")
	}
}

// LineFromCalc output must pass validation for every shape internal/tax
// produces, and carry its amounts unchanged.
func TestLineFromCalcAgreesWithTax(t *testing.T) {
	ppn := ppn12()
	cases := []struct {
		code string
		incl bool
		l    lineIn
	}{
		{"01", false, lineIn{Goods, "a", UnitPiece, "3", "333.33", "0", []tax.Rate{ppn}}},
		{"01", true, lineIn{Goods, "b", UnitPiece, "7", "1000.01", "13.37", []tax.Rate{ppn}}},
		{"04", false, lineIn{Goods, "c", UnitPiece, "1", "1000000", "0", []tax.Rate{ppn}}},
		{"04", true, lineIn{Services, "d", UnitHour, "0.5", "99999.99", "0", []tax.Rate{ppn}}},
		{"04", true, lineIn{Goods, "e", UnitKilogram, "2.25", "17.5", "1", []tax.Rate{ppn}}},
		{"08", false, lineIn{Services, "f", UnitActivity, "1", "5000000", "250000", []tax.Rate{ppn}}},
	}
	for _, c := range cases {
		ls := calcLines(t, c.code, c.incl, []lineIn{c.l})
		inv := Invoice{Date: date("2026-12-01"), TrxCode: c.code, Buyer: buyerB, Lines: ls}
		if c.code == "08" {
			inv.AddInfo, inv.FacilityStamp = "TD.00501", "TD.01101"
		}
		if err := inv.Validate(); err != nil {
			t.Errorf("%s incl=%v %s: %v (line %+v)", c.code, c.incl, c.l.name, err, ls[0])
		}
	}
	// Rp1.000.000 under code 04: DPP nilai lain 916.666 and PPN 110.000.
	l := calcLines(t, "04", false, []lineIn{{Goods, "x", UnitPiece, "1", "1000000", "0", []tax.Rate{ppn}}})[0]
	if !l.OtherTaxBase.Equal(d("916666")) || !l.VAT.Equal(d("110000")) || !l.VATRate.Equal(d("12")) {
		t.Errorf("code 04 line = %+v", l)
	}
}

func validInvoice() Invoice {
	return Invoice{Date: date("2026-12-01"), TrxCode: "01", Buyer: buyerB, Lines: []Line{{
		Kind: Goods, Name: "Barang", Unit: UnitPiece, Price: d("1000"), Qty: d("2"), TotalDiscount: d("0"),
		TaxBase: d("2000"), OtherTaxBase: d("2000"), VATRate: d("12"), VAT: d("240"), STLGRate: d("0"), STLG: d("0"),
	}}}
}

func TestInvoiceValidationErrors(t *testing.T) {
	if err := validInvoice().Validate(); err != nil {
		t.Fatalf("valid invoice: %v", err)
	}
	cases := []struct {
		name        string
		mod         func(*Invoice)
		field, code string
	}{
		{"no date", func(i *Invoice) { i.Date = datex.Date{} }, "date", "required"},
		{"bad trx code", func(i *Invoice) { i.TrxCode = "11" }, "trx_code", "invalid_transaction_code"},
		{"07 without add info", func(i *Invoice) { i.TrxCode = "07" }, "add_info", "required"},
		{"08 without add info", func(i *Invoice) { i.TrxCode = "08" }, "add_info", "required"},
		{"add info on 01", func(i *Invoice) { i.AddInfo = "TD.00501" }, "add_info", "only_for_facility_codes"},
		{"bad add info", func(i *Invoice) { i.TrxCode, i.AddInfo = "07", "5" }, "add_info", "invalid_add_info"},
		{"stamp mismatch", func(i *Invoice) { i.TrxCode, i.AddInfo, i.FacilityStamp = "07", "TD.00502", "TD.01103" }, "facility_stamp", "facility_stamp_mismatch"},
		{"custom doc not allowed", func(i *Invoice) { i.TrxCode, i.AddInfo, i.CustomDoc = "07", "TD.00503", "X" }, "custom_doc", "custom_doc_not_allowed"},
		{"bad month year", func(i *Invoice) { i.CustomDocMonthYear = "132026" }, "custom_doc_month_year", "invalid_month_year"},
		{"short buyer tin", func(i *Invoice) { i.Buyer.TIN = "123456789012345" }, "buyer.tin", "invalid_tin"},
		{"buyer idtku 21 digits", func(i *Invoice) { i.Buyer.IDTKU = "002000000000000200000" }, "buyer.idtku", "invalid_idtku"},
		{"buyer idtku other tin", func(i *Invoice) { i.Buyer.IDTKU = "0030000000000003000000" }, "buyer.idtku", "idtku_tin_mismatch"},
		{"tin buyer abroad", func(i *Invoice) { i.Buyer.Country = "SGP" }, "buyer.country", "tin_requires_idn"},
		{"nik without number", func(i *Invoice) { i.Buyer = Buyer{Document: DocNationalID, Name: "A"} }, "buyer.document_number", "required"},
		{"nik bad", func(i *Invoice) { i.Buyer = Buyer{Document: DocNationalID, DocumentNumber: "12", Name: "A"} }, "buyer.document_number", "invalid_nik"},
		{"bad buyer document", func(i *Invoice) { i.Buyer.Document = "NIK" }, "buyer.document", "invalid_buyer_document"},
		{"06 needs passport", func(i *Invoice) { i.TrxCode = "06" }, "buyer.document", "passport_required"},
		{"no lines", func(i *Invoice) { i.Lines = nil }, "lines", "required"},
		{"bad kind", func(i *Invoice) { i.Lines[0].Kind = "C" }, "lines.0.kind", "invalid_kind"},
		{"code 5 digits", func(i *Invoice) { i.Lines[0].Code = "12345" }, "lines.0.code", "invalid_code"},
		{"unknown code", func(i *Invoice) { i.Lines[0].Code = "999999" }, "lines.0.code", "unknown_code"},
		{"bad unit", func(i *Invoice) { i.Lines[0].Unit = "PCS" }, "lines.0.unit", "invalid_unit"},
		{"no name", func(i *Invoice) { i.Lines[0].Name = " " }, "lines.0.name", "required"},
		{"qty 3 decimals", func(i *Invoice) { i.Lines[0].Qty = d("2.001") }, "lines.0.qty", "too_many_decimals"},
		{"qty zero", func(i *Invoice) { i.Lines[0].Qty = d("0") }, "lines.0.qty", "must_be_positive"},
		{"fractional tax base", func(i *Invoice) { i.Lines[0].TaxBase = d("2000.5") }, "lines.0.tax_base", "not_whole_rupiah"},
		{"negative price", func(i *Invoice) { i.Lines[0].Price = d("-1") }, "lines.0.price", "negative"},
		{"tax base mismatch", func(i *Invoice) {
			i.Lines[0].TaxBase, i.Lines[0].OtherTaxBase, i.Lines[0].VAT = d("1999"), d("1999"), d("239")
		}, "lines.0.tax_base", "tax_base_mismatch"},
		{"other base on 01", func(i *Invoice) { i.Lines[0].OtherTaxBase = d("1833") }, "lines.0.other_tax_base", "must_equal_tax_base"},
		{"other base above base", func(i *Invoice) { i.Lines[0].OtherTaxBase = d("2001") }, "lines.0.other_tax_base", "exceeds_tax_base"},
		{"04 not 11/12", func(i *Invoice) { i.TrxCode = "04" }, "lines.0.other_tax_base", "other_tax_base_not_11_12"},
		{"vat off", func(i *Invoice) { i.Lines[0].VAT = d("242") }, "lines.0.vat", "vat_mismatch"},
		{"stlg off", func(i *Invoice) { i.Lines[0].STLGRate = d("20") }, "lines.0.stlg", "stlg_mismatch"},
		{"rate over 100", func(i *Invoice) { i.Lines[0].VATRate = d("120") }, "lines.0.vat_rate", "invalid_rate"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inv := validInvoice()
			inv.Lines = append([]Line(nil), inv.Lines...)
			c.mod(&inv)
			err := inv.Validate()
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("want ValidationError, got %v", err)
			}
			if !ve.Has(c.field, c.code) {
				t.Errorf("want %s %s, got %v", c.field, c.code, ve.Errors)
			}
		})
	}
}

func TestTaxInvoicesXMLFileErrors(t *testing.T) {
	inv := validInvoice()
	inv.Lines[0].Unit = "X"
	_, err := TaxInvoicesXML(Taxpayer{TIN: "0010000000000001", IDTKU: "0099999999999999000000"}, []Invoice{validInvoice(), inv})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("got %v", err)
	}
	if !ve.Has("seller.idtku", "idtku_tin_mismatch") || !ve.Has("invoices.1.lines.0.unit", "invalid_unit") {
		t.Errorf("errors = %v", ve.Errors)
	}
	if ve.Fields()["invoices.1.lines.0.unit"] != "invalid_unit" {
		t.Error("Fields() missing entry")
	}
	if _, err := TaxInvoicesXML(seller, nil); err == nil {
		t.Error("empty file accepted")
	}
	many := make([]Invoice, MaxInvoicesPerFile+1)
	for i := range many {
		many[i] = validInvoice()
	}
	if _, err := TaxInvoicesXML(seller, many); !errors.As(err, &ve) || !ve.Has("invoices", "too_many_invoices") {
		t.Errorf("1001 invoices: %v", err)
	}
}

func TestNonTINBuyerPlaceholders(t *testing.T) {
	out, err := TaxInvoicesXML(seller, sampleInvoices(t)[3:])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<BuyerTin>0000000000000000</BuyerTin>", "<BuyerDocument>National ID</BuyerDocument>",
		"<BuyerDocumentNumber>3171000000000009</BuyerDocumentNumber>", "<BuyerIDTKU>000000</BuyerIDTKU>", "<BuyerCountry>IDN</BuyerCountry>"} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestReferenceData(t *testing.T) {
	if len(Units) != 39 {
		t.Errorf("units = %d", len(Units))
	}
	if _, ok := GoodsServiceCode(Goods, "000000"); !ok {
		t.Error("goods 000000 missing")
	}
	if _, ok := GoodsServiceCode(Services, "000000"); !ok {
		t.Error("services 000000 missing")
	}
	if n := len(BPPUObjectCodes()); n != 198 {
		t.Errorf("object codes = %d", n)
	}
	// Every object code the tax master seeds must be importable.
	for _, oc := range []string{tax.ObjectCodeJasaKonsultan, tax.ObjectCodeJasaTeknik, tax.ObjectCodeJasaManajemen,
		tax.ObjectCodeJasaSoftware, tax.ObjectCodeSewaHarta, tax.ObjectCodeRoyalti, tax.ObjectCodeSewaTanahBangunan,
		tax.ObjectCodeUMKM, tax.ObjectCodePPh22BUMN} {
		if _, ok := BPPUObjectCode(oc); !ok {
			t.Errorf("tax master code %s not in BPPU list", oc)
		}
	}
}
