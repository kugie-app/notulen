package reports

import (
	"fmt"
	"time"
)

// labels holds every user-visible string in the reports, Indonesian first.
var labels = map[string][2]string{
	// Report titles (also used for file names).
	"trial_balance":     {"Neraca Saldo", "Trial Balance"},
	"balance_sheet":     {"Neraca", "Balance Sheet"},
	"profit_loss":       {"Laba Rugi", "Profit and Loss"},
	"cash_flow":         {"Arus Kas", "Cash Flow Statement"},
	"cash_summary":      {"Ringkasan Kas", "Cash Summary"},
	"general_ledger":    {"Buku Besar", "General Ledger"},
	"journal":           {"Jurnal Umum", "Journal Report"},
	"equity_changes":    {"Perubahan Ekuitas", "Changes in Equity"},
	"executive_summary": {"Ringkasan Eksekutif", "Executive Summary"},

	// Columns.
	"col_account":      {"Akun", "Account"},
	"col_code":         {"Kode", "Code"},
	"col_description":  {"Keterangan", "Description"},
	"col_date":         {"Tanggal", "Date"},
	"col_number":       {"Nomor", "Number"},
	"col_source":       {"Sumber", "Source"},
	"col_debit":        {"Debit", "Debit"},
	"col_credit":       {"Kredit", "Credit"},
	"col_balance":      {"Saldo", "Balance"},
	"col_amount":       {"Jumlah", "Amount"},
	"col_open_debit":   {"Saldo awal debit", "Opening debit"},
	"col_open_credit":  {"Saldo awal kredit", "Opening credit"},
	"col_move_debit":   {"Mutasi debit", "Period debit"},
	"col_move_credit":  {"Mutasi kredit", "Period credit"},
	"col_close_debit":  {"Saldo akhir debit", "Closing debit"},
	"col_close_credit": {"Saldo akhir kredit", "Closing credit"},
	"col_total":        {"Total", "Total"},
	"col_metric":       {"Ukuran", "Metric"},
	"col_this_month":   {"Bulan ini", "This month"},
	"col_last_month":   {"Bulan lalu", "Last month"},

	// Balance sheet.
	"assets":                   {"Aset", "Assets"},
	"current_assets":           {"Aset lancar", "Current assets"},
	"fixed_assets":             {"Aset tetap", "Fixed assets"},
	"other_assets":             {"Aset lainnya", "Other assets"},
	"fixed_assets_cost":        {"Harga perolehan", "At cost"},
	"total_assets":             {"Total aset", "Total assets"},
	"liabilities_equity":       {"Liabilitas dan ekuitas", "Liabilities and equity"},
	"liabilities":              {"Liabilitas", "Liabilities"},
	"current_liabilities":      {"Liabilitas jangka pendek", "Current liabilities"},
	"long_term_liabilities":    {"Liabilitas jangka panjang", "Long-term liabilities"},
	"total_liabilities":        {"Total liabilitas", "Total liabilities"},
	"equity":                   {"Ekuitas", "Equity"},
	"total_equity":             {"Total ekuitas", "Total equity"},
	"total_liabilities_equity": {"Total liabilitas dan ekuitas", "Total liabilities and equity"},
	"current_year_profit":      {"Laba tahun berjalan", "Current year earnings"},
	"prior_years_unclosed":     {"Laba tahun lalu (belum tutup buku)", "Prior years' earnings (not yet closed)"},
	"total_prefix":             {"Total", "Total"},

	// Profit and loss.
	"revenue_section":       {"Pendapatan", "Revenue"},
	"total_revenue":         {"Total pendapatan", "Total revenue"},
	"cogs_section":          {"Beban pokok penjualan", "Cost of goods sold"},
	"total_cogs":            {"Total beban pokok penjualan", "Total cost of goods sold"},
	"gross_profit":          {"Laba kotor", "Gross profit"},
	"opex_section":          {"Beban operasional", "Operating expenses"},
	"total_opex":            {"Total beban operasional", "Total operating expenses"},
	"operating_profit":      {"Laba operasional", "Operating profit"},
	"other_income_section":  {"Pendapatan lainnya", "Other income"},
	"total_other_income":    {"Total pendapatan lainnya", "Total other income"},
	"other_expense_section": {"Beban lainnya", "Other expenses"},
	"total_other_expense":   {"Total beban lainnya", "Total other expenses"},
	"net_profit":            {"Laba bersih", "Net profit"},

	// Cash flow.
	"operating_activities": {"Arus kas dari aktivitas operasi", "Cash flows from operating activities"},
	"investing_activities": {"Arus kas dari aktivitas investasi", "Cash flows from investing activities"},
	"financing_activities": {"Arus kas dari aktivitas pendanaan", "Cash flows from financing activities"},
	"net_operating":        {"Kas bersih dari aktivitas operasi", "Net cash from operating activities"},
	"net_investing":        {"Kas bersih dari aktivitas investasi", "Net cash from investing activities"},
	"net_financing":        {"Kas bersih dari aktivitas pendanaan", "Net cash from financing activities"},
	"adjustments":          {"Penyesuaian", "Adjustments"},
	"add_depreciation":     {"Penyusutan dan amortisasi", "Depreciation and amortisation"},
	"change_in":            {"Perubahan", "Change in"},
	"net_change_cash":      {"Kenaikan (penurunan) kas bersih", "Net increase (decrease) in cash"},
	"cash_beginning":       {"Kas dan bank awal periode", "Cash and bank at beginning of period"},
	"cash_end":             {"Kas dan bank akhir periode", "Cash and bank at end of period"},
	"money_in":             {"Uang masuk", "Money in"},
	"money_out":            {"Uang keluar", "Money out"},
	"total_money_in":       {"Total uang masuk", "Total money in"},
	"total_money_out":      {"Total uang keluar", "Total money out"},

	// General ledger and journal.
	"opening_balance": {"Saldo awal", "Opening balance"},
	"closing_balance": {"Saldo akhir", "Closing balance"},

	// Changes in equity.
	"equity_opening":       {"Saldo awal", "Opening balance"},
	"equity_profit":        {"Laba bersih tahun berjalan", "Net profit for the year"},
	"equity_movements":     {"Setoran, penarikan dan perubahan lain", "Contributions, drawings and other changes"},
	"equity_close":         {"Tutup buku ke laba ditahan", "Year-end close to retained earnings"},
	"equity_closing":       {"Saldo akhir", "Closing balance"},
	"undistributed_profit": {"Laba belum ditutup", "Unclosed earnings"},

	// Executive summary.
	"cash_bank_balance": {"Saldo kas dan bank", "Cash and bank balance"},
	"income":            {"Pendapatan", "Income"},
	"expenses":          {"Beban", "Expenses"},
	"profit":            {"Laba", "Profit"},
	"receivables":       {"Piutang", "Receivables"},
	"payables":          {"Utang", "Payables"},

	// Categories.
	"cat_cash_bank":               {"Kas dan bank", "Cash and bank"},
	"cat_receivable":              {"Piutang usaha", "Accounts receivable"},
	"cat_inventory":               {"Persediaan", "Inventory"},
	"cat_other_current_asset":     {"Aset lancar lainnya", "Other current assets"},
	"cat_fixed_asset":             {"Aset tetap", "Fixed assets"},
	"cat_depreciation":            {"Akumulasi penyusutan", "Accumulated depreciation"},
	"cat_other_asset":             {"Aset lainnya", "Other assets"},
	"cat_payable":                 {"Utang usaha", "Accounts payable"},
	"cat_credit_card":             {"Kartu kredit", "Credit cards"},
	"cat_other_current_liability": {"Liabilitas jangka pendek lainnya", "Other current liabilities"},
	"cat_long_term_liability":     {"Liabilitas jangka panjang", "Long-term liabilities"},
	"cat_equity":                  {"Ekuitas", "Equity"},
	"cat_revenue":                 {"Pendapatan", "Revenue"},
	"cat_other_income":            {"Pendapatan lainnya", "Other income"},
	"cat_cogs":                    {"Beban pokok penjualan", "Cost of goods sold"},
	"cat_expense":                 {"Beban", "Expenses"},
	"cat_other_expense":           {"Beban lainnya", "Other expenses"},

	// Journal sources.
	"src_manual":                {"Jurnal umum", "Journal entry"},
	"src_opening_balance":       {"Saldo awal", "Opening balance"},
	"src_year_close":            {"Tutup buku", "Year-end close"},
	"src_sales_invoice":         {"Faktur penjualan", "Sales invoice"},
	"src_purchase_bill":         {"Tagihan pembelian", "Purchase bill"},
	"src_expense":               {"Biaya", "Expense"},
	"src_reimbursement":         {"Reimburse", "Reimbursement"},
	"src_reimbursement_payment": {"Pembayaran reimburse", "Reimbursement payment"},
	"src_receive_payment":       {"Penerimaan pembayaran", "Payment received"},
	"src_purchase_payment":      {"Pembayaran pembelian", "Bill payment"},
	"src_bank_transfer":         {"Transfer bank", "Bank transfer"},
	"src_bank_deposit":          {"Terima uang", "Bank deposit"},
	"src_bank_withdrawal":       {"Kirim uang", "Bank withdrawal"},
	"src_depreciation":          {"Penyusutan", "Depreciation"},
	"src_fixed_asset":           {"Aset tetap", "Fixed asset"},
	"src_sales_return":          {"Retur penjualan", "Sales return"},
	"src_purchase_return":       {"Retur pembelian", "Purchase return"},
	"src_stock_adjustment":      {"Penyesuaian stok", "Stock adjustment"},
}

func label(lang, key string) string {
	l, ok := labels[key]
	if !ok {
		return key
	}
	if lang == "en" {
		return l[1]
	}
	return l[0]
}

func sourceLabel(lang, src string) string {
	if _, ok := labels["src_"+src]; ok {
		return label(lang, "src_"+src)
	}
	return src
}

var monthsID = []string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
var monthsIDShort = []string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}

// longDate is "31 Desember 2026" / "31 December 2026".
func longDate(lang string, t time.Time) string {
	if lang == "en" {
		return t.Format("2 January 2006")
	}
	return fmt.Sprintf("%d %s %d", t.Day(), monthsID[t.Month()-1], t.Year())
}

// shortDate is "31 Des 2026" / "31 Dec 2026".
func shortDate(lang string, t time.Time) string {
	if lang == "en" {
		return t.Format("2 Jan 2006")
	}
	return fmt.Sprintf("%d %s %d", t.Day(), monthsIDShort[t.Month()-1], t.Year())
}

// monthLabel is "Des 2026" / "Dec 2026".
func monthLabel(lang string, t time.Time) string {
	if lang == "en" {
		return t.Format("Jan 2006")
	}
	return fmt.Sprintf("%s %d", monthsIDShort[t.Month()-1], t.Year())
}

func asOfPeriod(lang string, t time.Time) string {
	if lang == "en" {
		return "As of " + longDate(lang, t)
	}
	return "Per " + longDate(lang, t)
}

func rangePeriod(lang string, from, to time.Time) string {
	return longDate(lang, from) + " – " + longDate(lang, to)
}

// spanLabel is a short column header for a range.
func spanLabel(lang string, from, to time.Time) string {
	if from.Day() == 1 && isMonthEnd(to) && from.Year() == to.Year() && from.Month() == to.Month() {
		return monthLabel(lang, from)
	}
	if from.Day() == 1 && isMonthEnd(to) {
		return monthLabel(lang, from) + " – " + monthLabel(lang, to)
	}
	return shortDate(lang, from) + " – " + shortDate(lang, to)
}

func fileRange(from, to time.Time) string {
	return from.Format("2006-01-02") + "_" + to.Format("2006-01-02")
}
