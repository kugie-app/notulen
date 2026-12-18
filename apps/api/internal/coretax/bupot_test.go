package coretax

import (
	"bytes"
	"errors"
	"testing"
)

var withholder = Taxpayer{TIN: "0010000000000001", IDTKU: "0010000000000001000000"}

func sampleWithholdings() []Withholding {
	return []Withholding{
		{ // PPh 23 on consulting services
			PeriodMonth: 11, PeriodYear: 2026, CounterpartTIN: "0040000000000004", CounterpartIDTKU: "0040000000000004000000",
			ObjectCode: "24-104-03", TaxBase: d("15000000"), Rate: d("2"),
			DocumentType: DocCommercialInvoice, DocumentNumber: "INV-K&S/2026/<77>", DocumentDate: date("2026-11-02"),
			WithholdingDate: date("2026-11-10"),
		},
		{ // PPh 4(2) on an office rent, individual landlord identified by NIK
			PeriodMonth: 11, PeriodYear: 2026, CounterpartTIN: "3171000000000009", CounterpartIDTKU: "3171000000000009000000",
			ObjectCode: "28-403-02", TaxBase: d("25000000"), Rate: d("10"),
			DocumentType: DocContract, DocumentNumber: "SEWA/2026/01", DocumentDate: date("2026-01-05"),
			WithholdingDate: date("2026-11-30"),
		},
		{ // PPh 23 with a DTP facility and a decimal rate base
			PeriodMonth: 12, PeriodYear: 2026, CounterpartTIN: "0050000000000005", CounterpartIDTKU: "0050000000000005000002",
			Facility: FacilityDTP, ObjectCode: "24-104-24", TaxBase: d("1250000.50"), Rate: d("2"),
			DocumentType: DocPaymentProof, DocumentNumber: "PAY-0091", DocumentDate: date("2026-12-01"),
			WithholdingDate: date("2026-12-01"),
		},
	}
}

func TestWithholdingsXMLGolden(t *testing.T) {
	out, err := WithholdingsXML(withholder, sampleWithholdings())
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "bppu.golden.xml", out)
	for _, want := range []string{`<SP2DNumber xsi:nil="true"></SP2DNumber>`, "<TaxCertificate>N/A</TaxCertificate>",
		"<GovTreasurerOpt>N/A</GovTreasurerOpt>", "<DocumentNumber>INV-K&amp;S/2026/&lt;77&gt;</DocumentNumber>",
		"<TaxBase>1250000.5</TaxBase>", "<WithholdingDate>2026-11-10</WithholdingDate>"} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("missing %s", want)
		}
	}
	// Official XSD from DJP's BPPU converter.
	xsdValidate(t, "BpuBulk.xsd", out)
}

func validWithholding() Withholding { return sampleWithholdings()[0] }

func TestWithholdingValidationErrors(t *testing.T) {
	if err := validWithholding().Validate(); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name        string
		mod         func(*Withholding)
		field, code string
	}{
		{"month 13", func(w *Withholding) { w.PeriodMonth = 13 }, "period_month", "invalid_month"},
		{"year 2024", func(w *Withholding) { w.PeriodYear = 2024 }, "period_year", "invalid_year"},
		{"no counterpart", func(w *Withholding) { w.CounterpartTIN = "" }, "counterpart_tin", "required"},
		{"bad counterpart", func(w *Withholding) { w.CounterpartTIN = "00400000000000" }, "counterpart_tin", "invalid_tin"},
		{"idtku other tin", func(w *Withholding) { w.CounterpartIDTKU = "0050000000000005000000" }, "counterpart_idtku", "idtku_tin_mismatch"},
		{"bad facility", func(w *Withholding) { w.Facility = "SKB" }, "facility", "invalid_facility"},
		{"bad object code", func(w *Withholding) { w.ObjectCode = "24-104" }, "object_code", "invalid_object_code"},
		{"unknown object code", func(w *Withholding) { w.ObjectCode = "99-999-99" }, "object_code", "unknown_object_code"},
		{"zero base", func(w *Withholding) { w.TaxBase = d("0") }, "tax_base", "must_be_positive"},
		{"base 3 decimals", func(w *Withholding) { w.TaxBase = d("1.001") }, "tax_base", "too_many_decimals"},
		{"rate mismatch", func(w *Withholding) { w.Rate = d("3") }, "rate", "rate_mismatch"},
		{"bad document", func(w *Withholding) { w.DocumentType = "Invoice" }, "document_type", "invalid_document_type"},
		{"no document number", func(w *Withholding) { w.DocumentNumber = "" }, "document_number", "required"},
		{"no document date", func(w *Withholding) { w.DocumentDate = date("0001-01-01") }, "document_date", "required"},
		{"withheld before period", func(w *Withholding) { w.WithholdingDate = date("2026-10-31") }, "withholding_date", "before_period"},
		{"direct without sp2d", func(w *Withholding) { w.GovTreasurerOpt = "Direct" }, "sp2d_number", "required"},
		{"bad treasurer opt", func(w *Withholding) { w.GovTreasurerOpt = "Cash" }, "gov_treasurer_opt", "invalid_gov_treasurer_opt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := validWithholding()
			c.mod(&w)
			var ve *ValidationError
			if err := w.Validate(); !errors.As(err, &ve) || !ve.Has(c.field, c.code) {
				t.Errorf("want %s %s, got %v", c.field, c.code, err)
			}
		})
	}
	// PPh 23 at double rate (recipient without NPWP) and a facility rate pass.
	w := validWithholding()
	w.Rate = d("4")
	if err := w.Validate(); err != nil {
		t.Errorf("double PPh 23 rate: %v", err)
	}
	w.Rate, w.Facility = d("0"), FacilitySKB23
	if err := w.Validate(); err != nil {
		t.Errorf("facility rate: %v", err)
	}
	var ve *ValidationError
	if _, err := WithholdingsXML(Taxpayer{TIN: "1", IDTKU: ""}, nil); !errors.As(err, &ve) ||
		!ve.Has("withholder.tin", "invalid_tin") || !ve.Has("withholder.idtku", "required") || !ve.Has("items", "required") {
		t.Errorf("file errors: %v", err)
	}
}
