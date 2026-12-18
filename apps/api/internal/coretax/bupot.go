package coretax

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
)

// Facility (TaxCertificate) codes on a withholding slip, from DJP's BPPU
// converter.
const (
	FacilityNone       = "N/A"          // Tanpa fasilitas
	FacilitySKB22      = "TaxExAr22"    // SKB PPh 22
	FacilitySKB23      = "TaxExAr23"    // SKB PPh 23
	FacilitySKBDeposit = "TaxExIntDep"  // SKB interest on deposits and savings
	FacilitySKBLand    = "TaxExIntPhtb" // SKB transfer of land and buildings
	FacilityDTP        = "DTP"          // PPh borne by the government
	FacilityPP23       = "PP23"         // Surat Keterangan PP 23/2018 (UMKM)
	FacilityOther      = "ETC"          // other facility
	treasurerNone      = "N/A"
	treasurerImprest   = "Imprest" // uang persediaan (government only)
	treasurerDirect    = "Direct"  // pembayaran langsung (government only)
)

// Facilities lists the TaxCertificate values.
var Facilities = []string{FacilityNone, FacilitySKB22, FacilitySKB23, FacilitySKBDeposit, FacilitySKBLand, FacilityDTP, FacilityPP23, FacilityOther}

// Reference document kinds (Document) on a withholding slip, from the REF
// sheet of DJP's BPPU converter v.3. The XSD embedded in that workbook
// still lists an older, shorter set (see SOURCES.md); these are the values
// the converter offers.
const (
	DocAnnouncement      = "Announcement"      // Pengumuman
	DocCommercialInvoice = "CommercialInvoice" // Surat tagihan (invoice)
	DocContract          = "Contract"          // Kontrak
	DocCurrentAccount    = "CurrentAccount"    // Jasa giro
	DocDecree            = "Decree"
	DocDeedOfEngagement  = "DeedOfEngagement" // Akta perjanjian
	DocDeedOfGeneral     = "DeedOfGeneral"    // Akta RUPS
	DocOther             = "Other"
	DocOtherFacilityDoc  = "OtherFacilityDoc"
	DocPaymentProof      = "PaymentProof" // Bukti pembayaran
	DocStatementLetter   = "StatementLetter"
	DocTaxInvoice        = "TaxInvoice" // Faktur pajak
	DocTaxRegulationDoc  = "TaxRegulationDoc"
	DocTradeConfirmation = "TradeConfirmation"
)

// ReferenceDocuments lists the Document values.
var ReferenceDocuments = []string{DocAnnouncement, DocCommercialInvoice, DocContract, DocCurrentAccount, DocDecree,
	DocDeedOfEngagement, DocDeedOfGeneral, DocOther, DocOtherFacilityDoc, DocPaymentProof, DocStatementLetter,
	DocTaxInvoice, DocTaxRegulationDoc, DocTradeConfirmation}

// ObjectCode is a tax object code (Kode Objek Pajak) DJP's BPPU converter
// accepts, with its statutory rate in percent ("0" where the rate varies).
type ObjectCode struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Rate string `json:"rate"`
}

// BPPUObjectCode looks up a code in the BPPU converter's list (PPh 4(2),
// 15, 22 and 23; 198 codes).
func BPPUObjectCode(code string) (ObjectCode, bool) {
	c, ok := bppuObjectCodes[code]
	return c, ok
}

// BPPUObjectCodes returns the BPPU converter's object codes sorted by code.
func BPPUObjectCodes() []ObjectCode {
	out := make([]ObjectCode, 0, len(bppuObjectCodes))
	for _, k := range sortedKeys(bppuObjectCodes) {
		out = append(out, bppuObjectCodes[k])
	}
	return out
}

// Withholding is one withholding slip (bukti potong unifikasi, BPPU).
type Withholding struct {
	// PeriodMonth (1-12) and PeriodYear are the tax period (masa pajak).
	PeriodMonth int
	PeriodYear  int
	// CounterpartTIN is the income recipient's 16-digit NPWP or NIK.
	CounterpartTIN string
	// CounterpartIDTKU is the recipient's 22-digit NITKU
	// (HeadOfficeIDTKU(CounterpartTIN) for a head office or individual).
	CounterpartIDTKU string
	// Facility is the TaxCertificate; empty means FacilityNone.
	Facility string
	// ObjectCode is the tax object code, e.g. "24-104-03".
	ObjectCode string
	// TaxBase is the withholding base (DPP), > 0.
	TaxBase decimal.Decimal
	// Rate is the percent withheld. Without a facility it must be the
	// object code's statutory rate (or double it for PPh 23, art. 23(1a)).
	Rate decimal.Decimal
	// DocumentType is one of ReferenceDocuments; DocumentNumber and
	// DocumentDate identify the document the withholding is based on.
	DocumentType   string
	DocumentNumber string
	DocumentDate   datex.Date
	// WithholdingDate is the date of withholding; not before the period.
	WithholdingDate datex.Date
	// GovTreasurerOpt and SP2DNumber are for government withholders only;
	// leave empty otherwise.
	GovTreasurerOpt string
	SP2DNumber      string
}

var reObjectCode = regexp.MustCompile(`^[0-9]{2}-[0-9]{3}-[0-9]{2}$`)

// ValidateWithholdings checks the withholder and slips and returns a
// *ValidationError, or nil.
func ValidateWithholdings(withholder Taxpayer, items []Withholding) error {
	var e errs
	checkTaxpayer(&e, "withholder", withholder)
	if len(items) == 0 {
		e.add("items", "required")
	}
	for i, w := range items {
		w.check(&e, fmt.Sprintf("items.%d.", i))
	}
	return e.err()
}

// Validate checks one slip on its own. Field paths are relative to it.
func (w Withholding) Validate() error {
	var e errs
	w.check(&e, "")
	return e.err()
}

func (w Withholding) facility() string {
	if w.Facility == "" {
		return FacilityNone
	}
	return w.Facility
}

func (w Withholding) treasurer() string {
	if w.GovTreasurerOpt == "" {
		return treasurerNone
	}
	return w.GovTreasurerOpt
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (w Withholding) check(e *errs, p string) {
	periodOK := true
	if w.PeriodMonth < 1 || w.PeriodMonth > 12 {
		e.add(p+"period_month", "invalid_month")
		periodOK = false
	}
	if w.PeriodYear < 2025 || w.PeriodYear > 9999 { // Coretax started January 2025
		e.add(p+"period_year", "invalid_year")
		periodOK = false
	}
	switch {
	case w.CounterpartTIN == "":
		e.add(p+"counterpart_tin", "required")
	case !reTIN.MatchString(w.CounterpartTIN):
		e.add(p+"counterpart_tin", "invalid_tin")
	}
	switch {
	case w.CounterpartIDTKU == "":
		e.add(p+"counterpart_idtku", "required")
	case !reIDTKU.MatchString(w.CounterpartIDTKU):
		e.add(p+"counterpart_idtku", "invalid_idtku")
	case reTIN.MatchString(w.CounterpartTIN) && !strings.HasPrefix(w.CounterpartIDTKU, w.CounterpartTIN):
		e.add(p+"counterpart_idtku", "idtku_tin_mismatch")
	}
	if !contains(Facilities, w.facility()) {
		e.add(p+"facility", "invalid_facility")
	}
	var oc ObjectCode
	ocOK := false
	switch {
	case w.ObjectCode == "":
		e.add(p+"object_code", "required")
	case !reObjectCode.MatchString(w.ObjectCode):
		e.add(p+"object_code", "invalid_object_code")
	default:
		if oc, ocOK = BPPUObjectCode(w.ObjectCode); !ocOK {
			e.add(p+"object_code", "unknown_object_code")
		}
	}
	switch {
	case !w.TaxBase.IsPositive():
		e.add(p+"tax_base", "must_be_positive")
	case !maxDecimals(w.TaxBase, 2):
		e.add(p+"tax_base", "too_many_decimals")
	}
	rateOK := true
	if w.Rate.IsNegative() || w.Rate.GreaterThan(decimal.NewFromInt(100)) {
		e.add(p+"rate", "invalid_rate")
		rateOK = false
	}
	// Without a facility the rate must be the object code's (DJP converter
	// note); PPh 23 is 100% higher for a recipient without an NPWP.
	if rateOK && ocOK && w.facility() == FacilityNone {
		ref := decimal.RequireFromString(oc.Rate)
		if ref.IsPositive() && !w.Rate.Equal(ref) &&
			!(strings.HasPrefix(w.ObjectCode, "24-") && w.Rate.Equal(ref.Mul(decimal.NewFromInt(2)))) {
			e.add(p+"rate", "rate_mismatch")
		}
	}
	switch {
	case w.DocumentType == "":
		e.add(p+"document_type", "required")
	case !contains(ReferenceDocuments, w.DocumentType):
		e.add(p+"document_type", "invalid_document_type")
	}
	if strings.TrimSpace(w.DocumentNumber) == "" {
		e.add(p+"document_number", "required")
	}
	if w.DocumentDate.IsZero() {
		e.add(p+"document_date", "required")
	}
	if w.WithholdingDate.IsZero() {
		e.add(p+"withholding_date", "required")
	} else if periodOK {
		start := time.Date(w.PeriodYear, time.Month(w.PeriodMonth), 1, 0, 0, 0, 0, time.UTC)
		if w.WithholdingDate.Before(start) {
			e.add(p+"withholding_date", "before_period")
		}
	}
	switch w.treasurer() {
	case treasurerNone, treasurerImprest:
	case treasurerDirect:
		if strings.TrimSpace(w.SP2DNumber) == "" {
			e.add(p+"sp2d_number", "required")
		}
	default:
		e.add(p+"gov_treasurer_opt", "invalid_gov_treasurer_opt")
	}
}

// XML shapes, in the element order of the XSD embedded in DJP's BPPU
// converter v.3.

type xBpuBulk struct {
	XMLName xml.Name `xml:"BpuBulk"`
	XSI     string   `xml:"xmlns:xsi,attr"`
	TIN     string   `xml:"TIN"`
	Items   []xBpu   `xml:"ListOfBpu>Bpu"`
}

type xNillable struct {
	Nil   string `xml:"xsi:nil,attr,omitempty"`
	Value string `xml:",chardata"`
}

func nillable(s string) xNillable {
	if s == "" {
		return xNillable{Nil: "true"}
	}
	return xNillable{Value: s}
}

type xBpu struct {
	TaxPeriodMonth  int       `xml:"TaxPeriodMonth"`
	TaxPeriodYear   int       `xml:"TaxPeriodYear"`
	CounterpartTin  string    `xml:"CounterpartTin"`
	RecipientIDTKU  string    `xml:"IDPlaceOfBusinessActivityOfIncomeRecipient"`
	TaxCertificate  string    `xml:"TaxCertificate"`
	TaxObjectCode   string    `xml:"TaxObjectCode"`
	TaxBase         string    `xml:"TaxBase"`
	Rate            string    `xml:"Rate"`
	Document        string    `xml:"Document"`
	DocumentNumber  string    `xml:"DocumentNumber"`
	DocumentDate    string    `xml:"DocumentDate"`
	WithholderIDTKU string    `xml:"IDPlaceOfBusinessActivity"`
	GovTreasurerOpt string    `xml:"GovTreasurerOpt"`
	SP2DNumber      xNillable `xml:"SP2DNumber"`
	WithholdingDate string    `xml:"WithholdingDate"`
}

// WithholdingsXML validates and writes a BpuBulk file for Coretax's e-Bupot
// BPPU import. On invalid input it returns a *ValidationError and no bytes.
func WithholdingsXML(withholder Taxpayer, items []Withholding) ([]byte, error) {
	if err := ValidateWithholdings(withholder, items); err != nil {
		return nil, err
	}
	doc := xBpuBulk{XSI: "http://www.w3.org/2001/XMLSchema-instance", TIN: withholder.TIN}
	for _, w := range items {
		doc.Items = append(doc.Items, xBpu{
			TaxPeriodMonth:  w.PeriodMonth,
			TaxPeriodYear:   w.PeriodYear,
			CounterpartTin:  w.CounterpartTIN,
			RecipientIDTKU:  w.CounterpartIDTKU,
			TaxCertificate:  w.facility(),
			TaxObjectCode:   w.ObjectCode,
			TaxBase:         num(w.TaxBase),
			Rate:            num(w.Rate),
			Document:        w.DocumentType,
			DocumentNumber:  w.DocumentNumber,
			DocumentDate:    w.DocumentDate.Format(datex.Layout),
			WithholderIDTKU: withholder.IDTKU,
			GovTreasurerOpt: w.treasurer(),
			SP2DNumber:      nillable(w.SP2DNumber),
			WithholdingDate: w.WithholdingDate.Format(datex.Layout),
		})
	}
	return encode(doc)
}
