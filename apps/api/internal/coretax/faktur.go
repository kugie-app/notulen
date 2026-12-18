package coretax

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
)

// MaxInvoicesPerFile is the most tax invoices one Coretax import file may
// carry (DJP guidance as reported by the tax press; see SOURCES.md).
const MaxInvoicesPerFile = 1000

// ItemKind is GoodService/Opt.
type ItemKind string

const (
	Goods    ItemKind = "A" // barang
	Services ItemKind = "B" // jasa
)

// BuyerDocument is how the buyer is identified (TaxInvoice/BuyerDocument).
type BuyerDocument string

// Buyer document kinds. DJP's November 2024 field guide words them "TIN,
// NIK, Passport, Other"; the values its converter templates write are the
// ones below (see SOURCES.md).
const (
	DocTIN        BuyerDocument = "TIN"
	DocNationalID BuyerDocument = "National ID" // NIK
	DocPassport   BuyerDocument = "Passport"
	DocOtherID    BuyerDocument = "Other ID"
)

// Country codes (ISO 3166-1 alpha-3). Note DJP's own 2024 sample XML writes
// "IND", which is India; Indonesia is "IDN".
const CountryIndonesia = "IDN"

// Placeholders Coretax expects when the buyer has no NPWP.
const (
	NoTIN   = "0000000000000000"
	NoIDTKU = "000000"
)

// Buyer is the customer on a tax invoice.
type Buyer struct {
	// Document is how the buyer is identified. Empty means DocTIN.
	Document BuyerDocument
	// TIN is the buyer's 16-digit NPWP. Leave empty when Document is not
	// DocTIN (NoTIN is written).
	TIN string
	// IDTKU is the buyer's 22-digit NITKU when Document is DocTIN
	// (HeadOfficeIDTKU(TIN) for a head office). Leave empty otherwise
	// (NoIDTKU is written).
	IDTKU string
	// DocumentNumber is the NIK, passport or other ID number when Document
	// is not DocTIN.
	DocumentNumber string
	// Country is the ISO alpha-3 country code; empty means IDN.
	Country string
	Name    string
	Address string
	Email   string
}

// Line is one goods or services line of a tax invoice. Amounts are taken
// as-is from internal/tax (see LineFromCalc); this package never
// recomputes them, it only checks they agree.
type Line struct {
	Kind ItemKind
	// Code is the 6-digit DJP goods/services code; empty writes "000000".
	Code string
	Name string
	// Unit is a DJP unit code such as UnitPiece ("UM.0021").
	Unit string
	// Price is the unit price before VAT (max 2 decimals).
	Price decimal.Decimal
	// Qty is the quantity (max 2 decimals).
	Qty decimal.Decimal
	// TotalDiscount is the line's total discount (max 2 decimals), so that
	// TaxBase = floor(Price × Qty − TotalDiscount).
	TotalDiscount decimal.Decimal
	// TaxBase is the DPP in whole rupiah.
	TaxBase decimal.Decimal
	// OtherTaxBase is the DPP nilai lain in whole rupiah; equal to TaxBase
	// unless the transaction code is 04 or 05.
	OtherTaxBase decimal.Decimal
	VATRate      decimal.Decimal // percent, e.g. 12
	VAT          decimal.Decimal // whole rupiah
	STLGRate     decimal.Decimal // PPnBM percent
	STLG         decimal.Decimal // PPnBM, whole rupiah
}

// Invoice is one tax invoice (faktur pajak keluaran).
type Invoice struct {
	// Date is the tax invoice date.
	Date datex.Date
	// TrxCode is the transaction code "01".."10" (see tax.TransactionCodes).
	TrxCode string
	// AddInfo is the facility code (keterangan tambahan, "TD.005nn"); only
	// for TrxCode 07 and 08, where it is required.
	AddInfo string
	// CustomDoc is the supporting document number, allowed only for some
	// AddInfo codes (see customDocAllowed).
	CustomDoc string
	// CustomDocMonthYear is the supporting document's period as MMYYYY.
	CustomDocMonthYear string
	// RefDesc is a free reference; Notulen puts its own invoice number here.
	RefDesc string
	// FacilityStamp is the facility stamp code ("TD.011nn") for TrxCode
	// 07/08; its number must match AddInfo's.
	FacilityStamp string
	Buyer         Buyer
	Lines         []Line
}

var (
	reGSCode    = regexp.MustCompile(`^[0-9]{6}$`)
	reAddInfo   = regexp.MustCompile(`^TD\.005([0-9]{2})$`)
	reStamp     = regexp.MustCompile(`^TD\.011([0-9]{2})$`)
	reMonthYear = regexp.MustCompile(`^(0[1-9]|1[0-2])[0-9]{4}$`)
	reCountry   = regexp.MustCompile(`^[A-Z]{3}$`)
	reNIK       = reTIN
)

// customDocAllowed lists, per transaction code, the AddInfo numbers whose
// invoices may carry CustomDoc (DJP field guide: 07 with 1, 2, 8, 9, 11,
// 12, 17, 18, 21, 25, 26; 08 with 5, 8, 9, 10).
var customDocAllowed = map[string]map[int]bool{
	"07": {1: true, 2: true, 8: true, 9: true, 11: true, 12: true, 17: true, 18: true, 21: true, 25: true, 26: true},
	"08": {5: true, 8: true, 9: true, 10: true},
}

var (
	eleven = decimal.NewFromInt(11)
	twelve = decimal.NewFromInt(12)
)

// ValidateTaxInvoices checks seller and invoices and returns a *ValidationError, or nil.
func ValidateTaxInvoices(seller Taxpayer, invs []Invoice) error {
	var e errs
	checkTaxpayer(&e, "seller", seller)
	switch {
	case len(invs) == 0:
		e.add("invoices", "required")
	case len(invs) > MaxInvoicesPerFile:
		e.add("invoices", "too_many_invoices")
	}
	for i, inv := range invs {
		inv.check(&e, fmt.Sprintf("invoices.%d.", i))
	}
	return e.err()
}

// Validate checks one invoice on its own. Field paths are relative to the
// invoice ("buyer.tin", "lines.0.unit").
func (inv Invoice) Validate() error {
	var e errs
	inv.check(&e, "")
	return e.err()
}

func (inv Invoice) check(e *errs, p string) {
	if inv.Date.IsZero() {
		e.add(p+"date", "required")
	}
	code, codeOK := tax.TransactionCodeByCode(inv.TrxCode)
	switch {
	case inv.TrxCode == "":
		e.add(p+"trx_code", "required")
	case !codeOK:
		e.add(p+"trx_code", "invalid_transaction_code")
	}
	facility := codeOK && code.PPNNotCollected // 07, 08

	// Facility codes.
	addNum := -1
	if inv.AddInfo != "" {
		if m := reAddInfo.FindStringSubmatch(inv.AddInfo); m == nil {
			e.add(p+"add_info", "invalid_add_info")
		} else {
			addNum, _ = strconv.Atoi(m[1])
		}
	}
	if facility && inv.AddInfo == "" {
		e.add(p+"add_info", "required")
	}
	if codeOK && !facility && inv.AddInfo != "" {
		e.add(p+"add_info", "only_for_facility_codes")
	}
	if inv.FacilityStamp != "" {
		m := reStamp.FindStringSubmatch(inv.FacilityStamp)
		switch {
		case m == nil:
			e.add(p+"facility_stamp", "invalid_facility_stamp")
		case codeOK && !facility:
			e.add(p+"facility_stamp", "only_for_facility_codes")
		case addNum >= 0:
			if n, _ := strconv.Atoi(m[1]); n != addNum {
				e.add(p+"facility_stamp", "facility_stamp_mismatch")
			}
		}
	}
	if inv.CustomDoc != "" && codeOK && addNum >= 0 && !customDocAllowed[inv.TrxCode][addNum] {
		e.add(p+"custom_doc", "custom_doc_not_allowed")
	}
	if inv.CustomDoc != "" && codeOK && !facility {
		e.add(p+"custom_doc", "custom_doc_not_allowed")
	}
	if inv.CustomDocMonthYear != "" {
		if !reMonthYear.MatchString(inv.CustomDocMonthYear) {
			e.add(p+"custom_doc_month_year", "invalid_month_year")
		} else if inv.CustomDoc == "" {
			e.add(p+"custom_doc_month_year", "requires_custom_doc")
		}
	}

	inv.Buyer.check(e, p+"buyer.", inv.TrxCode)

	if len(inv.Lines) == 0 {
		e.add(p+"lines", "required")
	}
	for i, l := range inv.Lines {
		l.check(e, fmt.Sprintf("%slines.%d.", p, i), inv.TrxCode)
	}
}

func (b Buyer) document() BuyerDocument {
	if b.Document == "" {
		return DocTIN
	}
	return b.Document
}

func (b Buyer) country() string {
	if b.Country == "" {
		return CountryIndonesia
	}
	return b.Country
}

func (b Buyer) check(e *errs, p, trxCode string) {
	doc := b.document()
	switch doc {
	case DocTIN:
		switch {
		case b.TIN == "":
			e.add(p+"tin", "required")
		case !reTIN.MatchString(b.TIN) || b.TIN == NoTIN:
			e.add(p+"tin", "invalid_tin")
		}
		switch {
		case b.IDTKU == "":
			e.add(p+"idtku", "required")
		case !reIDTKU.MatchString(b.IDTKU):
			e.add(p+"idtku", "invalid_idtku")
		case reTIN.MatchString(b.TIN) && !strings.HasPrefix(b.IDTKU, b.TIN):
			e.add(p+"idtku", "idtku_tin_mismatch")
		}
		if b.country() != CountryIndonesia {
			e.add(p+"country", "tin_requires_idn")
		}
	case DocNationalID, DocPassport, DocOtherID:
		if b.TIN != "" && b.TIN != NoTIN {
			e.add(p+"tin", "only_for_tin_document")
		}
		if b.IDTKU != "" && b.IDTKU != NoIDTKU {
			e.add(p+"idtku", "only_for_tin_document")
		}
		switch {
		case b.DocumentNumber == "":
			e.add(p+"document_number", "required")
		case doc == DocNationalID && !reNIK.MatchString(b.DocumentNumber):
			e.add(p+"document_number", "invalid_nik")
		}
		if strings.TrimSpace(b.Name) == "" {
			e.add(p+"name", "required")
		}
	default:
		e.add(p+"document", "invalid_buyer_document")
	}
	if !reCountry.MatchString(b.country()) {
		e.add(p+"country", "invalid_country")
	}
	if trxCode == "06" && doc != DocPassport {
		e.add(p+"document", "passport_required")
	}
	if b.Email != "" && !strings.Contains(b.Email, "@") {
		e.add(p+"email", "invalid_email")
	}
}

func (l Line) code() string {
	if l.Code == "" {
		return "000000"
	}
	return l.Code
}

func (l Line) check(e *errs, p, trxCode string) {
	switch l.Kind {
	case Goods, Services:
		if !reGSCode.MatchString(l.code()) {
			e.add(p+"code", "invalid_code")
		} else if _, ok := GoodsServiceCode(l.Kind, l.code()); !ok {
			e.add(p+"code", "unknown_code")
		}
	case "":
		e.add(p+"kind", "required")
	default:
		e.add(p+"kind", "invalid_kind")
	}
	if strings.TrimSpace(l.Name) == "" {
		e.add(p+"name", "required")
	}
	if l.Unit == "" {
		e.add(p+"unit", "required")
	} else if _, ok := UnitByCode(l.Unit); !ok {
		e.add(p+"unit", "invalid_unit")
	}

	ok := true
	nonNeg := func(f string, d decimal.Decimal, dec int32, decCode string) {
		if d.IsNegative() {
			e.add(p+f, "negative")
			ok = false
		} else if !maxDecimals(d, dec) {
			e.add(p+f, decCode)
			ok = false
		}
	}
	nonNeg("price", l.Price, 2, "too_many_decimals")
	nonNeg("qty", l.Qty, 2, "too_many_decimals")
	nonNeg("total_discount", l.TotalDiscount, 2, "too_many_decimals")
	nonNeg("tax_base", l.TaxBase, 0, "not_whole_rupiah")
	nonNeg("other_tax_base", l.OtherTaxBase, 0, "not_whole_rupiah")
	nonNeg("vat", l.VAT, 0, "not_whole_rupiah")
	nonNeg("stlg", l.STLG, 0, "not_whole_rupiah")
	if l.Qty.IsZero() {
		e.add(p+"qty", "must_be_positive")
		ok = false
	}
	for _, r := range []struct {
		f string
		v decimal.Decimal
	}{{"vat_rate", l.VATRate}, {"stlg_rate", l.STLGRate}} {
		if r.v.IsNegative() || r.v.GreaterThan(decimal.NewFromInt(100)) {
			e.add(p+r.f, "invalid_rate")
			ok = false
		}
	}
	if !ok {
		return
	}

	// TaxBase = (Price × Qty) − TotalDiscount, truncated to whole rupiah.
	if !l.Price.Mul(l.Qty).Sub(l.TotalDiscount).Floor().Equal(l.TaxBase) {
		e.add(p+"tax_base", "tax_base_mismatch")
	}
	// OtherTaxBase.
	switch {
	case l.OtherTaxBase.GreaterThan(l.TaxBase):
		e.add(p+"other_tax_base", "exceeds_tax_base")
	case trxCode == "04" && l.VATRate.Equal(twelve):
		// PMK 131/2024: DPP nilai lain = 11/12 × DPP, truncated (internal/tax).
		if !l.OtherTaxBase.Equal(l.TaxBase.Mul(eleven).Div(twelve).Floor()) {
			e.add(p+"other_tax_base", "other_tax_base_not_11_12")
		}
	case trxCode != "04" && trxCode != "05" && !l.OtherTaxBase.Equal(l.TaxBase):
		e.add(p+"other_tax_base", "must_equal_tax_base")
	}
	// VAT = OtherTaxBase × VATRate. internal/tax computes code 04 PPN on the
	// exact (untruncated) DPP nilai lain, so allow up to 1 rupiah either way.
	if !within1(l.VAT, l.OtherTaxBase.Mul(l.VATRate).Div(decimal.NewFromInt(100))) {
		e.add(p+"vat", "vat_mismatch")
	}
	// STLG = base × STLGRate. DJP's guide uses OtherTaxBase; internal/tax
	// uses the DPP. They only differ under code 04; accept either.
	pct := func(b decimal.Decimal) decimal.Decimal { return b.Mul(l.STLGRate).Div(decimal.NewFromInt(100)) }
	if !within1(l.STLG, pct(l.OtherTaxBase)) && !within1(l.STLG, pct(l.TaxBase)) {
		e.add(p+"stlg", "stlg_mismatch")
	}
}

// LineFromCalc builds a Line from internal/tax's result for one document
// line, so the XML carries exactly the DPP, DPP nilai lain, PPN and PPnBM
// stored on the document.
//
// unitPrice and pricesIncludeTax are the document's entered unit price and
// flag. Coretax wants a VAT-exclusive Price with TaxBase = floor(Price × Qty
// − TotalDiscount), so:
//   - exclusive prices: Price = unitPrice.
//   - inclusive prices: Price = unitPrice × DPP / Net, truncated to 2
//     decimals (the unit price without VAT).
//
// and TotalDiscount = Price × Qty − DPP truncated to 2 decimals, which
// absorbs the line discount, the line's share of a document discount and
// the fraction internal/tax truncated away. If that would be negative, Price
// is raised to the smallest 2-decimal value that covers the DPP.
//
// VATRate and STLGRate come from the line's PPN and PPnBM entries.
func LineFromCalc(kind ItemKind, code, name, unit string, qty, unitPrice decimal.Decimal, pricesIncludeTax bool, r tax.LineResult) Line {
	l := Line{Kind: kind, Code: code, Name: name, Unit: unit, Qty: qty,
		TaxBase: r.DPP, OtherTaxBase: r.OtherDPP, VAT: r.PPN, STLG: r.PPnBM,
		VATRate: decimal.Zero, STLGRate: decimal.Zero}
	for _, t := range r.Taxes {
		if t.IsWithholding {
			continue
		}
		switch t.Kind {
		case tax.KindPPN:
			l.VATRate = t.Rate
		case tax.KindPPNBM:
			l.STLGRate = t.Rate
		}
	}
	price := unitPrice
	if pricesIncludeTax && r.Net.IsPositive() {
		price = unitPrice.Mul(r.DPP).Div(r.Net).Truncate(2)
	}
	if qty.IsPositive() && price.Mul(qty).LessThan(r.DPP) {
		// ceil to 2 decimals
		price = r.DPP.Div(qty).Mul(decimal.NewFromInt(100)).Ceil().Div(decimal.NewFromInt(100))
	}
	l.Price = price
	disc := price.Mul(qty).Sub(r.DPP).Truncate(2)
	if disc.IsNegative() {
		disc = decimal.Zero
	}
	l.TotalDiscount = disc
	return l
}

// XML shapes, in DJP's element order (Sample Faktur PK Template v.1.4).

type xTaxInvoiceBulk struct {
	XMLName  xml.Name      `xml:"TaxInvoiceBulk"`
	XSI      string        `xml:"xmlns:xsi,attr"`
	Schema   string        `xml:"xsi:noNamespaceSchemaLocation,attr"`
	TIN      string        `xml:"TIN"`
	Invoices []xTaxInvoice `xml:"ListOfTaxInvoice>TaxInvoice"`
}

type xTaxInvoice struct {
	TaxInvoiceDate      string         `xml:"TaxInvoiceDate"`
	TaxInvoiceOpt       string         `xml:"TaxInvoiceOpt"`
	TrxCode             string         `xml:"TrxCode"`
	AddInfo             string         `xml:"AddInfo"`
	CustomDoc           string         `xml:"CustomDoc"`
	CustomDocMonthYear  string         `xml:"CustomDocMonthYear"`
	RefDesc             string         `xml:"RefDesc"`
	FacilityStamp       string         `xml:"FacilityStamp"`
	SellerIDTKU         string         `xml:"SellerIDTKU"`
	BuyerTin            string         `xml:"BuyerTin"`
	BuyerDocument       string         `xml:"BuyerDocument"`
	BuyerCountry        string         `xml:"BuyerCountry"`
	BuyerDocumentNumber string         `xml:"BuyerDocumentNumber"`
	BuyerName           string         `xml:"BuyerName"`
	BuyerAdress         string         `xml:"BuyerAdress"` // sic: DJP's spelling
	BuyerEmail          string         `xml:"BuyerEmail"`
	BuyerIDTKU          string         `xml:"BuyerIDTKU"`
	Lines               []xGoodService `xml:"ListOfGoodService>GoodService"`
}

type xGoodService struct {
	Opt           string `xml:"Opt"`
	Code          string `xml:"Code"`
	Name          string `xml:"Name"`
	Unit          string `xml:"Unit"`
	Price         string `xml:"Price"`
	Qty           string `xml:"Qty"`
	TotalDiscount string `xml:"TotalDiscount"`
	TaxBase       string `xml:"TaxBase"`
	OtherTaxBase  string `xml:"OtherTaxBase"`
	VATRate       string `xml:"VATRate"`
	VAT           string `xml:"VAT"`
	STLGRate      string `xml:"STLGRate"`
	STLG          string `xml:"STLG"`
}

// TaxInvoicesXML validates and writes a TaxInvoiceBulk file for Coretax's
// e-Faktur Pajak Keluaran import. On invalid input it returns a
// *ValidationError and no bytes.
func TaxInvoicesXML(seller Taxpayer, invs []Invoice) ([]byte, error) {
	if err := ValidateTaxInvoices(seller, invs); err != nil {
		return nil, err
	}
	doc := xTaxInvoiceBulk{
		XSI:    "http://www.w3.org/2001/XMLSchema-instance",
		Schema: "TaxInvoice.xsd",
		TIN:    seller.TIN,
	}
	for _, inv := range invs {
		b := inv.Buyer
		x := xTaxInvoice{
			TaxInvoiceDate:     inv.Date.Format(datex.Layout),
			TaxInvoiceOpt:      "Normal",
			TrxCode:            inv.TrxCode,
			AddInfo:            inv.AddInfo,
			CustomDoc:          inv.CustomDoc,
			CustomDocMonthYear: inv.CustomDocMonthYear,
			RefDesc:            inv.RefDesc,
			FacilityStamp:      inv.FacilityStamp,
			SellerIDTKU:        seller.IDTKU,
			BuyerDocument:      string(b.document()),
			BuyerCountry:       b.country(),
			BuyerName:          b.Name,
			BuyerAdress:        b.Address,
			BuyerEmail:         b.Email,
		}
		if b.document() == DocTIN {
			x.BuyerTin, x.BuyerIDTKU = b.TIN, b.IDTKU
		} else {
			x.BuyerTin, x.BuyerIDTKU, x.BuyerDocumentNumber = NoTIN, NoIDTKU, b.DocumentNumber
		}
		for _, l := range inv.Lines {
			x.Lines = append(x.Lines, xGoodService{
				Opt: string(l.Kind), Code: l.code(), Name: l.Name, Unit: l.Unit,
				Price: num(l.Price), Qty: num(l.Qty), TotalDiscount: num(l.TotalDiscount),
				TaxBase: num(l.TaxBase), OtherTaxBase: num(l.OtherTaxBase),
				VATRate: num(l.VATRate), VAT: num(l.VAT), STLGRate: num(l.STLGRate), STLG: num(l.STLG),
			})
		}
		doc.Invoices = append(doc.Invoices, x)
	}
	return encode(doc)
}
