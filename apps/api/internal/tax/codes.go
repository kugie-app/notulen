package tax

// TransactionCode is a Coretax e-Faktur transaction detail code (kode
// transaksi 01-10), per PER-03/PJ/2022 as carried into Coretax by
// PER-11/PJ/2025. Labels are Notulen's own wording.
type TransactionCode struct {
	Code    string `json:"code"`
	Label   string `json:"label"`
	LabelEn string `json:"label_en"`
	// UsesOtherBase means the PPN base is DPP nilai lain (code 04).
	UsesOtherBase bool `json:"uses_other_base"`
	// PPNNotCollected means PPN is reported but not charged (07, 08).
	PPNNotCollected bool `json:"ppn_not_collected"`
}

// TransactionCodes lists codes 01-10.
var TransactionCodes = []TransactionCode{
	{Code: "01", Label: "Penyerahan kepada selain pemungut PPN", LabelEn: "Supply to a party that is not a VAT collector"},
	{Code: "02", Label: "Penyerahan kepada pemungut PPN instansi pemerintah", LabelEn: "Supply to a government VAT collector"},
	{Code: "03", Label: "Penyerahan kepada pemungut PPN selain instansi pemerintah", LabelEn: "Supply to a non-government VAT collector"},
	{Code: "04", Label: "Penyerahan dengan DPP nilai lain", LabelEn: "Supply with an other-value tax base (DPP nilai lain)", UsesOtherBase: true},
	{Code: "05", Label: "Penyerahan dengan besaran tertentu", LabelEn: "Supply at a deemed (specified) VAT amount"},
	{Code: "06", Label: "Penyerahan kepada orang pribadi pemegang paspor luar negeri", LabelEn: "Supply to a foreign passport holder (tourist VAT refund)"},
	{Code: "07", Label: "Penyerahan dengan fasilitas PPN tidak dipungut atau ditanggung pemerintah", LabelEn: "Supply with VAT not collected or borne by the government", PPNNotCollected: true},
	{Code: "08", Label: "Penyerahan dengan fasilitas dibebaskan dari pengenaan PPN", LabelEn: "Supply exempt from VAT", PPNNotCollected: true},
	{Code: "09", Label: "Penyerahan aktiva yang semula tidak untuk diperjualbelikan", LabelEn: "Sale of assets not originally held for sale"},
	{Code: "10", Label: "Penyerahan lainnya", LabelEn: "Other supplies"},
}

// TransactionCodeByCode looks a code up.
func TransactionCodeByCode(code string) (TransactionCode, bool) {
	for _, c := range TransactionCodes {
		if c.Code == code {
			return c, true
		}
	}
	return TransactionCode{}, false
}

// Sales transaction types (the Coretax document kind for output VAT).
var SalesTransactionTypes = []string{"CTAS_INVOICE", "CTAS_DELIVERY", "CTAS_EXPORT", "DIGUNGGUNG"}

// Purchase transaction types (input VAT): tax invoice, import, domestic
// acquisition (self-assessed), non-creditable, aggregated.
var PurchaseTransactionTypes = []string{"CTAS_INVOICE", "IMPORT", "DOMESTIC_ACQUISITION", "NON_CREDITABLE", "DIGUNGGUNG"}

// ValidSalesType reports whether t is a sales transaction type.
func ValidSalesType(t string) bool { return contains(SalesTransactionTypes, t) }

// ValidPurchaseType reports whether t is a purchase transaction type.
func ValidPurchaseType(t string) bool { return contains(PurchaseTransactionTypes, t) }

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
