// expenses screens (PRO-1995). Indonesian is the source of truth; en must have the same keys.

export const expensesId = {
  "nav.expenses": "Biaya",
  "reports.expensesByAccount": "Biaya per akun",
  "reports.expensesByAccount.desc": "Biaya, PPN masukan dan total per akun biaya.",
  "reports.expensesByPayee": "Biaya per penerima",
  "reports.expensesByPayee.desc": "Biaya per pemasok atau penerima pembayaran.",
  "error.expense_void": "Biaya ini sudah dibatalkan.",
  "error.not_pay_later": "Biaya ini sudah dibayar langsung.",
  "error.required_for_pay_later": "Wajib diisi untuk biaya yang dibayar nanti.",
  "error.before_expense_date": "Tanggal tidak boleh sebelum tanggal biaya.",
  "error.tax_account_missing": "Akun pajak belum diatur.",
}

export const expensesEn: Record<keyof typeof expensesId, string> = {
  "nav.expenses": "Expenses",
  "reports.expensesByAccount": "Expenses by account",
  "reports.expensesByAccount.desc": "Cost, input VAT and total per expense account.",
  "reports.expensesByPayee": "Expenses by payee",
  "reports.expensesByPayee.desc": "Expenses per supplier or payee.",
  "error.expense_void": "This expense is void.",
  "error.not_pay_later": "This expense was paid at once.",
  "error.required_for_pay_later": "Required for an expense paid later.",
  "error.before_expense_date": "The date can't be before the expense date.",
  "error.tax_account_missing": "The tax account is not set up.",
}
