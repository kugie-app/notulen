package ledger

// SeedAccount is one account in the default chart of accounts. The default
// follows common Indonesian SME practice under SAK EMKM / SAK EP: five-digit
// codes grouped 1 assets, 2 liabilities, 3 equity, 4 revenue, 5 cost of
// goods sold, 6 expenses, 7 other income, 8 other expenses.
type SeedAccount struct {
	Code     string
	Name     string // Indonesian
	NameEn   string
	Category string
	Parent   string // parent code, "" for top level
	Header   bool
	Mapping  []string // mapping keys this account is the default for
}

// DefaultChart is seeded for every new business.
var DefaultChart = []SeedAccount{
	{Code: "1-0000", Name: "Aset", NameEn: "Assets", Category: "other_current_asset", Header: true},
	{Code: "1-1000", Name: "Kas dan Bank", NameEn: "Cash and Bank", Category: "cash_bank", Parent: "1-0000", Header: true},
	{Code: "1-1001", Name: "Kas", NameEn: "Cash on Hand", Category: "cash_bank", Parent: "1-1000", Mapping: []string{"cash_default"}},
	{Code: "1-1002", Name: "Kas Kecil", NameEn: "Petty Cash", Category: "cash_bank", Parent: "1-1000"},
	{Code: "1-1101", Name: "Bank", NameEn: "Bank Account", Category: "cash_bank", Parent: "1-1000", Mapping: []string{"bank_default"}},
	{Code: "1-1200", Name: "Piutang Usaha", NameEn: "Accounts Receivable", Category: "receivable", Parent: "1-0000", Mapping: []string{"ar"}},
	{Code: "1-1201", Name: "Piutang Belum Ditagih", NameEn: "Unbilled Receivables", Category: "receivable", Parent: "1-0000", Mapping: []string{"unbilled_ar"}},
	{Code: "1-1202", Name: "Cek dan Giro Diterima", NameEn: "Cheques and Giro Received", Category: "other_current_asset", Parent: "1-0000", Mapping: []string{"giro_receivable"}},
	{Code: "1-1300", Name: "Persediaan Barang", NameEn: "Inventory", Category: "inventory", Parent: "1-0000", Mapping: []string{"inventory"}},
	{Code: "1-1301", Name: "Persediaan Dalam Perjalanan", NameEn: "Inventory in Transit", Category: "inventory", Parent: "1-0000", Mapping: []string{"inventory_in_transit"}},
	{Code: "1-1400", Name: "Uang Muka Pembelian", NameEn: "Purchase Down Payments", Category: "other_current_asset", Parent: "1-0000", Mapping: []string{"purchase_deposit"}},
	{Code: "1-1401", Name: "Biaya Dibayar Dimuka", NameEn: "Prepaid Expenses", Category: "other_current_asset", Parent: "1-0000"},
	{Code: "1-1500", Name: "PPN Masukan", NameEn: "VAT In (Input VAT)", Category: "other_current_asset", Parent: "1-0000", Mapping: []string{"ppn_in"}},
	{Code: "1-1501", Name: "PPh 23 Dibayar Dimuka", NameEn: "Prepaid Income Tax Art. 23", Category: "other_current_asset", Parent: "1-0000", Mapping: []string{"pph23_prepaid"}},
	{Code: "1-1502", Name: "PPh 22 Dibayar Dimuka", NameEn: "Prepaid Income Tax Art. 22", Category: "other_current_asset", Parent: "1-0000", Mapping: []string{"pph22_prepaid"}},
	{Code: "1-1503", Name: "PPh 4(2) Dibayar Dimuka", NameEn: "Prepaid Final Income Tax 4(2)", Category: "other_current_asset", Parent: "1-0000", Mapping: []string{"pph42_prepaid"}},
	{Code: "1-1504", Name: "PPh 25 Dibayar Dimuka", NameEn: "Prepaid Income Tax Art. 25", Category: "other_current_asset", Parent: "1-0000", Mapping: []string{"pph25_prepaid"}},
	{Code: "1-1600", Name: "Aset Lancar Lainnya", NameEn: "Other Current Assets", Category: "other_current_asset", Parent: "1-0000"},
	{Code: "1-2000", Name: "Aset Tetap", NameEn: "Fixed Assets", Category: "fixed_asset", Parent: "1-0000", Header: true},
	{Code: "1-2001", Name: "Tanah", NameEn: "Land", Category: "fixed_asset", Parent: "1-2000"},
	{Code: "1-2002", Name: "Bangunan", NameEn: "Buildings", Category: "fixed_asset", Parent: "1-2000"},
	{Code: "1-2003", Name: "Kendaraan", NameEn: "Vehicles", Category: "fixed_asset", Parent: "1-2000"},
	{Code: "1-2004", Name: "Peralatan Kantor", NameEn: "Office Equipment", Category: "fixed_asset", Parent: "1-2000", Mapping: []string{"fixed_asset_default"}},
	{Code: "1-2005", Name: "Mesin", NameEn: "Machinery", Category: "fixed_asset", Parent: "1-2000"},
	{Code: "1-2100", Name: "Akumulasi Penyusutan", NameEn: "Accumulated Depreciation", Category: "depreciation", Parent: "1-0000", Header: true},
	{Code: "1-2102", Name: "Akumulasi Penyusutan Bangunan", NameEn: "Accum. Depreciation - Buildings", Category: "depreciation", Parent: "1-2100"},
	{Code: "1-2103", Name: "Akumulasi Penyusutan Kendaraan", NameEn: "Accum. Depreciation - Vehicles", Category: "depreciation", Parent: "1-2100"},
	{Code: "1-2104", Name: "Akumulasi Penyusutan Peralatan Kantor", NameEn: "Accum. Depreciation - Office Equipment", Category: "depreciation", Parent: "1-2100", Mapping: []string{"accumulated_depreciation_default"}},
	{Code: "1-2105", Name: "Akumulasi Penyusutan Mesin", NameEn: "Accum. Depreciation - Machinery", Category: "depreciation", Parent: "1-2100"},
	{Code: "1-3000", Name: "Aset Lainnya", NameEn: "Other Assets", Category: "other_asset", Parent: "1-0000"},
	{Code: "1-3001", Name: "Aset Tak Berwujud", NameEn: "Intangible Assets", Category: "other_asset", Parent: "1-0000"},

	{Code: "2-0000", Name: "Liabilitas", NameEn: "Liabilities", Category: "other_current_liability", Header: true},
	{Code: "2-1000", Name: "Utang Usaha", NameEn: "Accounts Payable", Category: "payable", Parent: "2-0000", Mapping: []string{"ap"}},
	{Code: "2-1001", Name: "Utang Barang Belum Ditagih", NameEn: "Goods Received Not Invoiced", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"grni"}},
	{Code: "2-1002", Name: "Cek dan Giro Keluar", NameEn: "Cheques and Giro Issued", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"giro_payable"}},
	{Code: "2-1100", Name: "Kartu Kredit", NameEn: "Credit Card", Category: "credit_card", Parent: "2-0000"},
	{Code: "2-1200", Name: "Uang Muka Penjualan", NameEn: "Customer Down Payments", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"sales_deposit"}},
	{Code: "2-1300", Name: "PPN Keluaran", NameEn: "VAT Out (Output VAT)", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"ppn_out"}},
	{Code: "2-1301", Name: "Utang PPN", NameEn: "VAT Payable", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"ppn_payable"}},
	{Code: "2-1302", Name: "Utang PPh 21", NameEn: "Income Tax Art. 21 Payable", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"pph21_payable"}},
	{Code: "2-1303", Name: "Utang PPh 23", NameEn: "Income Tax Art. 23 Payable", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"pph23_payable"}},
	{Code: "2-1304", Name: "Utang PPh 4(2)", NameEn: "Final Income Tax 4(2) Payable", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"pph42_payable"}},
	{Code: "2-1305", Name: "Utang PPh 15", NameEn: "Income Tax Art. 15 Payable", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"pph15_payable"}},
	{Code: "2-1306", Name: "Utang PPh 22", NameEn: "Income Tax Art. 22 Payable", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"pph22_payable"}},
	{Code: "2-1307", Name: "Utang PPh 25/29", NameEn: "Income Tax Art. 25/29 Payable", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"pph25_payable"}},
	{Code: "2-1308", Name: "Utang PPnBM", NameEn: "Luxury Goods Sales Tax Payable", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"ppnbm_out"}},
	{Code: "2-1400", Name: "Biaya Masih Harus Dibayar", NameEn: "Accrued Expenses", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"accrued_expenses"}},
	{Code: "2-1401", Name: "Utang Reimburse Karyawan", NameEn: "Employee Reimbursements Payable", Category: "other_current_liability", Parent: "2-0000", Mapping: []string{"employee_payable"}},
	{Code: "2-1500", Name: "Utang Gaji", NameEn: "Salaries Payable", Category: "other_current_liability", Parent: "2-0000"},
	{Code: "2-2000", Name: "Utang Bank Jangka Panjang", NameEn: "Long-term Bank Loans", Category: "long_term_liability", Parent: "2-0000"},
	{Code: "2-2001", Name: "Utang Pemegang Saham", NameEn: "Shareholder Loans", Category: "long_term_liability", Parent: "2-0000"},

	{Code: "3-0000", Name: "Ekuitas", NameEn: "Equity", Category: "equity", Header: true},
	{Code: "3-1000", Name: "Modal Disetor", NameEn: "Paid-in Capital", Category: "equity", Parent: "3-0000"},
	{Code: "3-1100", Name: "Prive", NameEn: "Owner Drawings", Category: "equity", Parent: "3-0000"},
	{Code: "3-2000", Name: "Laba Ditahan", NameEn: "Retained Earnings", Category: "equity", Parent: "3-0000", Mapping: []string{"retained_earnings"}},
	{Code: "3-2100", Name: "Laba Tahun Berjalan", NameEn: "Current Year Earnings", Category: "equity", Parent: "3-0000", Mapping: []string{"current_year_earnings"}},
	{Code: "3-9000", Name: "Ekuitas Saldo Awal", NameEn: "Opening Balance Equity", Category: "equity", Parent: "3-0000", Mapping: []string{"opening_balance_equity"}},

	{Code: "4-0000", Name: "Pendapatan", NameEn: "Revenue", Category: "revenue", Header: true},
	{Code: "4-1000", Name: "Penjualan", NameEn: "Sales", Category: "revenue", Parent: "4-0000", Mapping: []string{"sales_revenue"}},
	{Code: "4-1001", Name: "Pendapatan Jasa", NameEn: "Service Revenue", Category: "revenue", Parent: "4-0000", Mapping: []string{"service_revenue"}},
	{Code: "4-1100", Name: "Diskon Penjualan", NameEn: "Sales Discounts", Category: "revenue", Parent: "4-0000", Mapping: []string{"sales_discount"}},
	{Code: "4-1200", Name: "Retur Penjualan", NameEn: "Sales Returns", Category: "revenue", Parent: "4-0000", Mapping: []string{"sales_return"}},

	{Code: "5-0000", Name: "Beban Pokok Penjualan", NameEn: "Cost of Goods Sold", Category: "cogs", Header: true},
	{Code: "5-1000", Name: "Harga Pokok Penjualan", NameEn: "Cost of Goods Sold", Category: "cogs", Parent: "5-0000", Mapping: []string{"cogs"}},
	{Code: "5-1100", Name: "Diskon Pembelian", NameEn: "Purchase Discounts", Category: "cogs", Parent: "5-0000", Mapping: []string{"purchase_discount"}},
	{Code: "5-1200", Name: "Ongkos Kirim Pembelian", NameEn: "Freight In", Category: "cogs", Parent: "5-0000", Mapping: []string{"freight_in"}},
	{Code: "5-1300", Name: "Penyesuaian Persediaan", NameEn: "Inventory Adjustments", Category: "cogs", Parent: "5-0000", Mapping: []string{"inventory_adjustment"}},

	{Code: "6-0000", Name: "Beban Operasional", NameEn: "Operating Expenses", Category: "expense", Header: true},
	{Code: "6-1000", Name: "Beban Gaji dan Upah", NameEn: "Salaries and Wages", Category: "expense", Parent: "6-0000"},
	{Code: "6-1001", Name: "Beban Sewa", NameEn: "Rent Expense", Category: "expense", Parent: "6-0000"},
	{Code: "6-1002", Name: "Beban Listrik, Air dan Telepon", NameEn: "Utilities", Category: "expense", Parent: "6-0000"},
	{Code: "6-1003", Name: "Beban Internet dan Perangkat Lunak", NameEn: "Internet and Software", Category: "expense", Parent: "6-0000"},
	{Code: "6-1004", Name: "Beban Transportasi", NameEn: "Transport", Category: "expense", Parent: "6-0000"},
	{Code: "6-1005", Name: "Beban Perlengkapan Kantor", NameEn: "Office Supplies", Category: "expense", Parent: "6-0000"},
	{Code: "6-1006", Name: "Beban Pemasaran", NameEn: "Marketing", Category: "expense", Parent: "6-0000"},
	{Code: "6-1007", Name: "Beban Jasa Profesional", NameEn: "Professional Fees", Category: "expense", Parent: "6-0000"},
	{Code: "6-1008", Name: "Beban Makan dan Hiburan", NameEn: "Meals and Entertainment", Category: "expense", Parent: "6-0000"},
	{Code: "6-1009", Name: "Beban Perbaikan dan Pemeliharaan", NameEn: "Repairs and Maintenance", Category: "expense", Parent: "6-0000"},
	{Code: "6-1010", Name: "Beban Asuransi", NameEn: "Insurance", Category: "expense", Parent: "6-0000"},
	{Code: "6-1011", Name: "Beban Pajak dan Perizinan", NameEn: "Taxes and Licenses", Category: "expense", Parent: "6-0000"},
	{Code: "6-1012", Name: "Beban Penyusutan", NameEn: "Depreciation Expense", Category: "expense", Parent: "6-0000", Mapping: []string{"depreciation_expense_default"}},
	{Code: "6-1013", Name: "Beban Piutang Tak Tertagih", NameEn: "Bad Debt Expense", Category: "expense", Parent: "6-0000", Mapping: []string{"bad_debt"}},
	{Code: "6-1099", Name: "Beban Umum Lainnya", NameEn: "Other General Expenses", Category: "expense", Parent: "6-0000", Mapping: []string{"expense_default"}},

	{Code: "7-0000", Name: "Pendapatan Lainnya", NameEn: "Other Income", Category: "other_income", Header: true},
	{Code: "7-1000", Name: "Pendapatan Bunga", NameEn: "Interest Income", Category: "other_income", Parent: "7-0000", Mapping: []string{"interest_income"}},
	{Code: "7-1001", Name: "Laba Selisih Kurs", NameEn: "Foreign Exchange Gain", Category: "other_income", Parent: "7-0000"},
	{Code: "7-1002", Name: "Laba Pelepasan Aset Tetap", NameEn: "Gain on Disposal of Fixed Assets", Category: "other_income", Parent: "7-0000", Mapping: []string{"asset_disposal_gain"}},
	{Code: "7-1099", Name: "Pendapatan Lain-lain", NameEn: "Miscellaneous Income", Category: "other_income", Parent: "7-0000", Mapping: []string{"other_income_default"}},

	{Code: "8-0000", Name: "Beban Lainnya", NameEn: "Other Expenses", Category: "other_expense", Header: true},
	{Code: "8-1000", Name: "Beban Administrasi Bank", NameEn: "Bank Charges", Category: "other_expense", Parent: "8-0000", Mapping: []string{"bank_charges"}},
	{Code: "8-1001", Name: "Beban Bunga", NameEn: "Interest Expense", Category: "other_expense", Parent: "8-0000"},
	{Code: "8-1002", Name: "Rugi Selisih Kurs", NameEn: "Foreign Exchange Loss", Category: "other_expense", Parent: "8-0000"},
	{Code: "8-1003", Name: "Rugi Pelepasan Aset Tetap", NameEn: "Loss on Disposal of Fixed Assets", Category: "other_expense", Parent: "8-0000", Mapping: []string{"asset_disposal_loss"}},
	{Code: "8-1004", Name: "Pembulatan", NameEn: "Rounding", Category: "other_expense", Parent: "8-0000", Mapping: []string{"rounding"}},
	{Code: "8-1005", Name: "Beban Pajak Penghasilan", NameEn: "Income Tax Expense", Category: "other_expense", Parent: "8-0000", Mapping: []string{"income_tax_expense"}},
}

// MappingKeys lists every mapping key with its labels, in display order, for
// the "account mapping" settings screen.
var MappingKeys = []struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	LabelEn string `json:"label_en"`
	Group   string `json:"group"`
}{
	{"cash_default", "Kas default", "Default cash", "bank"},
	{"bank_default", "Bank default", "Default bank", "bank"},
	{"giro_receivable", "Cek/giro diterima", "Cheques/giro received", "bank"},
	{"giro_payable", "Cek/giro keluar", "Cheques/giro issued", "bank"},
	{"bank_charges", "Biaya bank", "Bank charges", "bank"},
	{"ar", "Piutang usaha", "Accounts receivable", "sales"},
	{"unbilled_ar", "Piutang belum ditagih", "Unbilled receivables", "sales"},
	{"sales_revenue", "Penjualan barang", "Product sales", "sales"},
	{"service_revenue", "Pendapatan jasa", "Service revenue", "sales"},
	{"sales_discount", "Diskon penjualan", "Sales discounts", "sales"},
	{"sales_return", "Retur penjualan", "Sales returns", "sales"},
	{"sales_deposit", "Uang muka penjualan", "Customer down payments", "sales"},
	{"bad_debt", "Piutang tak tertagih", "Bad debts", "sales"},
	{"ap", "Utang usaha", "Accounts payable", "purchases"},
	{"grni", "Barang diterima belum ditagih", "Goods received not invoiced", "purchases"},
	{"purchase_deposit", "Uang muka pembelian", "Purchase down payments", "purchases"},
	{"purchase_discount", "Diskon pembelian", "Purchase discounts", "purchases"},
	{"freight_in", "Ongkos kirim pembelian", "Freight in", "purchases"},
	{"expense_default", "Beban default", "Default expense", "purchases"},
	{"accrued_expenses", "Biaya masih harus dibayar", "Accrued expenses", "purchases"},
	{"employee_payable", "Utang reimburse karyawan", "Employee reimbursements payable", "purchases"},
	{"inventory", "Persediaan", "Inventory", "inventory"},
	{"inventory_in_transit", "Persediaan dalam perjalanan", "Inventory in transit", "inventory"},
	{"cogs", "Harga pokok penjualan", "Cost of goods sold", "inventory"},
	{"inventory_adjustment", "Penyesuaian persediaan", "Inventory adjustments", "inventory"},
	{"ppn_out", "PPN keluaran", "Output VAT", "tax"},
	{"ppn_in", "PPN masukan", "Input VAT", "tax"},
	{"ppn_payable", "Utang PPN", "VAT payable", "tax"},
	{"ppnbm_out", "PPnBM", "Luxury goods tax", "tax"},
	{"pph21_payable", "Utang PPh 21", "PPh 21 payable", "tax"},
	{"pph22_payable", "Utang PPh 22", "PPh 22 payable", "tax"},
	{"pph23_payable", "Utang PPh 23", "PPh 23 payable", "tax"},
	{"pph42_payable", "Utang PPh 4(2)", "PPh 4(2) payable", "tax"},
	{"pph15_payable", "Utang PPh 15", "PPh 15 payable", "tax"},
	{"pph25_payable", "Utang PPh 25/29", "PPh 25/29 payable", "tax"},
	{"pph22_prepaid", "PPh 22 dibayar dimuka", "Prepaid PPh 22", "tax"},
	{"pph23_prepaid", "PPh 23 dibayar dimuka", "Prepaid PPh 23", "tax"},
	{"pph42_prepaid", "PPh 4(2) dibayar dimuka", "Prepaid PPh 4(2)", "tax"},
	{"pph25_prepaid", "PPh 25 dibayar dimuka", "Prepaid PPh 25", "tax"},
	{"income_tax_expense", "Beban pajak penghasilan", "Income tax expense", "tax"},
	{"fixed_asset_default", "Aset tetap default", "Default fixed asset", "assets"},
	{"accumulated_depreciation_default", "Akumulasi penyusutan default", "Default accumulated depreciation", "assets"},
	{"depreciation_expense_default", "Beban penyusutan default", "Default depreciation expense", "assets"},
	{"asset_disposal_gain", "Laba pelepasan aset", "Gain on asset disposal", "assets"},
	{"asset_disposal_loss", "Rugi pelepasan aset", "Loss on asset disposal", "assets"},
	{"opening_balance_equity", "Ekuitas saldo awal", "Opening balance equity", "equity"},
	{"retained_earnings", "Laba ditahan", "Retained earnings", "equity"},
	{"current_year_earnings", "Laba tahun berjalan", "Current year earnings", "equity"},
	{"interest_income", "Pendapatan bunga", "Interest income", "other"},
	{"other_income_default", "Pendapatan lain-lain", "Other income", "other"},
	{"rounding", "Pembulatan", "Rounding", "other"},
}

// NormalDebit reports whether accounts in category increase with a debit.
func NormalDebit(category string) bool {
	switch category {
	case "cash_bank", "receivable", "inventory", "other_current_asset", "fixed_asset", "depreciation", "other_asset", "cogs", "expense", "other_expense":
		return true
	}
	return false
}

// TypeCode maps a category to the short account type code common in
// Indonesian account-list files, used by imports and exports.
var TypeCode = map[string]string{
	"cash_bank": "BANK", "receivable": "AREC", "inventory": "INTR", "other_current_asset": "OCAS",
	"fixed_asset": "FASS", "depreciation": "DEPR", "other_asset": "OASS", "payable": "APAY",
	"credit_card": "OCLY", "other_current_liability": "OCLY", "long_term_liability": "LTLY",
	"equity": "EQTY", "revenue": "REVE", "other_income": "OINC", "cogs": "COGS", "expense": "EXPS", "other_expense": "OEXP",
}

// IsBalanceSheet reports whether category is a balance sheet category.
func IsBalanceSheet(category string) bool {
	switch category {
	case "revenue", "other_income", "cogs", "expense", "other_expense":
		return false
	}
	return true
}
