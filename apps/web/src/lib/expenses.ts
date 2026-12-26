import { useQuery } from '@tanstack/react-query'
import { fromCents, toCents } from '@notulen/ui'
import { api, biz } from './api'
import type { CalcRequest } from './tax'

// Expenses (PRO-1995): direct spending, paid at once or later, with PPN and PPh.

export type ExpenseStatus = 'paid' | 'unpaid' | 'partial' | 'void'
export const EXPENSE_STATUSES: ExpenseStatus[] = ['unpaid', 'partial', 'paid', 'void']
export type PaymentMethod = '' | 'cash' | 'bank_transfer' | 'cheque_giro' | 'credit_card' | 'e_wallet' | 'other'
export const PAYMENT_METHODS: Exclude<PaymentMethod, ''>[] = ['bank_transfer', 'cash', 'cheque_giro', 'credit_card', 'e_wallet', 'other']

/** A row of GET /expenses. */
export interface ExpenseRow {
  id: string
  number: string
  date: string
  contact_id: string | null
  contact_name: string
  /** First line's account name */
  category: string
  memo: string
  status: ExpenseStatus
  due_date: string | null
  total: string
  amount_due: string
  balance_due: string
}

export interface ExpenseLine {
  id: string
  line_no: number
  account_id: string
  description: string
  amount: string
  tax_ids: string[] | null
  ppn_creditable: boolean
  dpp: string
  ppn: string
  total: string
}

export interface ExpenseWithholding {
  id: string
  tax_id: string
  kind: string
  object_code: string
  object_name: string
  base: string
  rate: string
  amount: string
  slip_number: string
  slip_date: string | null
}

export interface ExpensePayment {
  id: string
  number: string
  expense_id: string
  date: string
  account_id: string
  amount: string
  memo: string
  voided_at: string | null
  created_at: string
}

/** GET /expenses/{id}. */
export interface Expense {
  id: string
  number: string
  date: string
  contact_id: string | null
  department_id?: string | null
  pay_later: boolean
  pay_from_account_id: string | null
  payment_method: PaymentMethod
  due_date: string | null
  payment_terms_days: number
  prices_include_tax: boolean
  transaction_code: string
  memo: string
  subtotal: string
  dpp: string
  ppn: string
  total: string
  withholding: string
  amount_due: string
  amount_paid: string
  status: ExpenseStatus
  recurring_id: string | null
  voided_at: string | null
  created_at: string
  updated_at: string
  lines: ExpenseLine[] | null
  withholdings: ExpenseWithholding[] | null
  payments: ExpensePayment[] | null
}

export interface ExpenseLineInput {
  account_id: string
  description: string
  amount: string
  tax_ids: string[]
  ppn_creditable?: boolean
}

/** Body of POST and PUT /expenses (also a recurring template). */
export interface ExpenseInput {
  date: string
  contact_id: string | null
  /** Whose budget it counts towards */
  department_id?: string | null
  pay_later: boolean
  pay_from_account_id: string | null
  payment_method: PaymentMethod
  due_date: string
  payment_terms_days: number | null
  prices_include_tax: boolean
  transaction_code: string
  memo: string
  lines: ExpenseLineInput[]
  withholding_slips: Array<{ tax_id: string; slip_number: string; slip_date: string }>
  attachment_ids: string[]
}

export interface Recurring {
  id: string
  name: string
  template: Partial<ExpenseInput>
  day_of_month: number
  next_run: string
  end_date: string | null
  active: boolean
  last_run_at: string | null
  last_error: string
  created_at: string
}

export interface RecurringInput {
  name: string
  template: ExpenseInput
  day_of_month: number
  start_date: string
  end_date: string
  active: boolean
}

export interface Attachment {
  id: string
  file_name: string
  content_type: string
  size_bytes: number
  entity: string
  entity_id: string | null
  created_at: string
}

export const expenseKeys = {
  all: (id: string) => ['biz', id, 'expenses'] as const,
  list: (id: string, f: ExpenseFilter) => ['biz', id, 'expenses', 'list', f] as const,
  one: (id: string, expenseId: string) => ['biz', id, 'expenses', 'one', expenseId] as const,
  recurring: (id: string) => ['biz', id, 'expenses', 'recurring'] as const,
  attachments: (id: string, expenseId: string) => ['biz', id, 'expenses', 'attachments', expenseId] as const,
}

export interface ExpenseFilter {
  from?: string
  to?: string
  /** a status, or 'open' for unpaid and partial */
  status?: string
  q?: string
  contact_id?: string
}

export const useExpenses = (businessId: string, f: ExpenseFilter) =>
  useQuery({
    queryKey: expenseKeys.list(businessId, f),
    queryFn: ({ signal }) => api.get<ExpenseRow[]>(biz(businessId, '/expenses'), { ...f, limit: 500 }, signal),
    placeholderData: (prev) => prev,
  })

export const useExpense = (businessId: string, expenseId: string) =>
  useQuery({ queryKey: expenseKeys.one(businessId, expenseId), queryFn: ({ signal }) => api.get<Expense>(biz(businessId, `/expenses/${expenseId}`), undefined, signal), enabled: expenseId !== '' })

export const useRecurringExpenses = (businessId: string) =>
  useQuery({ queryKey: expenseKeys.recurring(businessId), queryFn: ({ signal }) => api.get<Recurring[]>(biz(businessId, '/recurring-expenses'), undefined, signal) })

export const useExpenseAttachments = (businessId: string, expenseId: string) =>
  useQuery({
    queryKey: expenseKeys.attachments(businessId, expenseId),
    queryFn: ({ signal }) => api.get<Attachment[]>(biz(businessId, '/attachments'), { entity: 'expense', entity_id: expenseId }, signal), enabled: expenseId !== '' })

/** Badge tone of an expense status. */
export function expenseStatusTone(s: string): 'positive' | 'warning' | 'negative' | 'faint' | 'neutral' {
  switch (s) {
    case 'paid':
      return 'positive'
    case 'partial':
      return 'warning'
    case 'unpaid':
      return 'warning'
    case 'void':
      return 'faint'
    default:
      return 'neutral'
  }
}

/** An unpaid or partly paid expense past its due date shows as overdue. */
export function isOverdue(e: Pick<ExpenseRow, 'status' | 'due_date'>, today: string): boolean {
  return (e.status === 'unpaid' || e.status === 'partial') && Boolean(e.due_date) && (e.due_date ?? '').slice(0, 10) < today
}

// ---- the editor form ----

export interface LineForm {
  key: string
  account_id: string | null
  description: string
  amount: string
  /** PPN (or PPnBM) tax on the line */
  vat_id: string | null
  /** PPh withheld on the line */
  pph_id: string | null
  ppn_creditable: boolean
}

export interface ExpenseForm {
  date: string
  contact_id: string | null
  department_id: string | null
  pay_later: boolean
  pay_from_account_id: string | null
  payment_method: PaymentMethod
  due_date: string
  prices_include_tax: boolean
  transaction_code: string
  memo: string
  lines: LineForm[]
  /** Slip numbers by PPh tax id */
  slips: Record<string, { slip_number: string; slip_date: string }>
  attachment_ids: string[]
}

let lineSeq = 0
export function blankLine(): LineForm {
  lineSeq += 1
  return { key: `l${lineSeq}`, account_id: null, description: '', amount: '', vat_id: null, pph_id: null, ppn_creditable: true }
}

export function blankExpense(date: string, payFrom: string | null = null): ExpenseForm {
  return {
    date,
    contact_id: null,
    department_id: null,
    pay_later: false,
    pay_from_account_id: payFrom,
    payment_method: 'bank_transfer',
    due_date: '',
    prices_include_tax: false,
    transaction_code: '',
    memo: '',
    lines: [blankLine()],
    slips: {},
    attachment_ids: [],
  }
}

/** Splits a line's tax ids into its VAT and PPh pickers. isWithholding tells them apart. */
export function splitTaxes(ids: string[] | null | undefined, isWithholding: (id: string) => boolean): { vat_id: string | null; pph_id: string | null } {
  let vat: string | null = null
  let pph: string | null = null
  for (const id of ids ?? []) {
    if (isWithholding(id)) pph ??= id
    else vat ??= id
  }
  return { vat_id: vat, pph_id: pph }
}

/** The form for an existing expense or a recurring template. */
type Loose<T> = { [K in keyof T]?: T[K] | null }

/** What the form can be filled from: an expense View or a recurring template. */
export type ExpenseSource = Loose<Omit<ExpenseInput, 'lines'>> & { lines?: Array<Loose<ExpenseLineInput>> | null; withholdings?: ExpenseWithholding[] | null }

export function expenseToForm(e: ExpenseSource, isWithholding: (id: string) => boolean, today: string): ExpenseForm {
  const f = blankExpense(today)
  const lines = (e.lines ?? []).map((l) => ({
    ...blankLine(),
    account_id: l.account_id ?? null,
    description: l.description ?? '',
    amount: l.amount ?? '',
    ppn_creditable: l.ppn_creditable ?? true,
    ...splitTaxes(l.tax_ids, isWithholding),
  }))
  const slips: ExpenseForm['slips'] = {}
  for (const w of e.withholdings ?? []) slips[w.tax_id] = { slip_number: w.slip_number, slip_date: (w.slip_date ?? '').slice(0, 10) }
  for (const s of e.withholding_slips ?? []) slips[s.tax_id] = { slip_number: s.slip_number, slip_date: s.slip_date }
  return {
    ...f,
    date: (e.date ?? today).slice(0, 10) || today,
    contact_id: e.contact_id ?? null,
    department_id: e.department_id ?? null,
    pay_later: e.pay_later ?? false,
    pay_from_account_id: e.pay_from_account_id ?? null,
    payment_method: e.payment_method ?? '',
    due_date: (e.due_date ?? '').slice(0, 10),
    prices_include_tax: e.prices_include_tax ?? false,
    transaction_code: e.transaction_code ?? '',
    memo: e.memo ?? '',
    lines: lines.length ? lines : [blankLine()],
    slips,
    attachment_ids: e.attachment_ids ?? [],
  }
}

/** Lines that say something: an account or an amount. */
export function usedLines(lines: LineForm[]): LineForm[] {
  return lines.filter((l) => l.account_id || (toCents(l.amount) ?? 0n) !== 0n)
}

const taxIds = (l: LineForm) => [l.vat_id, l.pph_id].filter((x): x is string => Boolean(x))

/** The API body for the form. */
export function formToInput(f: ExpenseForm): ExpenseInput {
  const lines = usedLines(f.lines)
  const pphIds = new Set(lines.map((l) => l.pph_id).filter((x): x is string => Boolean(x)))
  return {
    date: f.date,
    contact_id: f.contact_id,
    ...(f.department_id ? { department_id: f.department_id } : {}),
    pay_later: f.pay_later,
    pay_from_account_id: f.pay_later ? null : f.pay_from_account_id,
    payment_method: f.payment_method,
    due_date: f.pay_later ? f.due_date : '',
    payment_terms_days: null,
    prices_include_tax: f.prices_include_tax,
    transaction_code: f.transaction_code,
    memo: f.memo,
    lines: lines.map((l) => ({ account_id: l.account_id ?? '', description: l.description, amount: l.amount || '0', tax_ids: taxIds(l), ppn_creditable: l.ppn_creditable })),
    withholding_slips: Object.entries(f.slips)
      .filter(([id, s]) => pphIds.has(id) && (s.slip_number || s.slip_date))
      .map(([tax_id, s]) => ({ tax_id, slip_number: s.slip_number, slip_date: s.slip_date })),
    attachment_ids: f.attachment_ids,
  }
}

/** Body of POST /tax/calculate for a live preview: each line is qty 1 × amount. */
export function calcRequest(f: ExpenseForm): CalcRequest {
  const zero = { percent: '0', amount: '0' }
  return {
    date: f.date,
    prices_include_tax: f.prices_include_tax,
    transaction_code: f.transaction_code,
    discount: zero,
    lines: usedLines(f.lines).map((l) => ({ qty: '1', unit_price: l.amount || '0', discount: zero, tax_ids: taxIds(l), tax_group_id: null })),
  }
}

/** Sum of the line amounts before tax, shown while the calculator is loading. */
export function linesSubtotal(lines: LineForm[]): string {
  let s = 0n
  for (const l of lines) s += toCents(l.amount) ?? 0n
  return fromCents(s)
}

/** What is still owed on an expense. */
export function outstanding(e: Pick<Expense, 'amount_due' | 'amount_paid' | 'status'>): string {
  if (e.status === 'void') return '0.00'
  return fromCents((toCents(e.amount_due) ?? 0n) - (toCents(e.amount_paid) ?? 0n))
}
