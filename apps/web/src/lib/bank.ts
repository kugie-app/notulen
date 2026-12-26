import { useQuery } from '@tanstack/react-query'
import { fromCents, toCents } from '@notulen/ui'
import { api, biz } from './api'

// Cash and bank (PRO-1995): accounts, statement lines, matching, rules,
// reconciliation, transfers, receive/spend money and the giro register.

/** GET /bank-accounts: a cash/bank account on the overview. */
export interface BankAccountSummary {
  id: string
  code: string
  name: string
  bank_name: string
  bank_account_number: string
  book_balance: string
  statement_balance: string | null
  statement_date: string | null
  unmatched: number
  reconciled_through: string | null
}

export type StatementStatus = 'unmatched' | 'matched' | 'ignored' | 'created'

export interface StatementLineRow {
  id: string
  business_id: string
  account_id: string
  import_id: string | null
  date: string
  description: string
  reference: string
  /** Signed: money in positive */
  amount: string
  balance: string | null
  hash: string
  status: StatementStatus
  created_source_type: string
  created_source_id: string | null
  created_at: string
  updated_at: string
}

/** A live journal line on a bank account (book side). */
export interface Candidate {
  journal_line_id: string
  entry_id: string
  number: string
  date: string
  source_type: string
  source_id: string | null
  source_number: string
  memo: string
  description: string
  contact_id: string | null
  contact_name: string
  /** debit − credit: money in positive */
  amount: string
}

export interface BankRule {
  id: string
  business_id: string
  name: string
  bank_account_id: string | null
  contains: string
  direction: 'any' | 'in' | 'out'
  target_account_id: string
  contact_id: string | null
  priority: number
  active: boolean
  created_at: string
  updated_at: string
  /** GET /bank-rules only. */
  contact_name?: string
  bank_account_code?: string
  bank_account_name?: string
  target_account_code?: string
  target_account_name?: string
}

/** "1-1101 · Bank BCA" from a row's account code and name; '' when the row has none. */
export function accountText(code: string | null | undefined, name: string | null | undefined): string {
  if (!code && !name) return ''
  return [code, name].filter(Boolean).join(' · ')
}

export interface RuleInput {
  name: string
  bank_account_id: string | null
  contains: string
  direction: 'any' | 'in' | 'out'
  target_account_id: string
  contact_id: string | null
  priority: number
  active: boolean
}

/** An unpaid invoice, bill or expense that a bank line may be the payment of. */
export interface OpenDocument {
  type: 'sales_invoice' | 'purchase_bill' | 'expense'
  id: string
  number: string
  /** The supplier's invoice number */
  reference: string
  contact_id: string | null
  contact_name: string
  date: string
  due_date: string | null
  balance: string
  /** PPh the customer keeps back when paying the whole invoice */
  withheld: string
}

export interface Suggestion {
  kind: 'match' | 'payment' | 'rule'
  score: number
  reason: 'amount_date' | 'reference' | 'contact' | 'amount' | 'rule'
  candidate?: Candidate
  rule?: BankRule
  /** Days between the bank line and the book line (match suggestions). */
  days_apart?: number
  /** The document a payment suggestion settles. */
  document?: OpenDocument
  /** The bank line is less than what is open on the document. */
  partial?: boolean
}

/** PPh recorded with a payment suggestion: only when the bank line is the balance less that PPh. */
export function paymentWithheld(amount: string, d: Pick<OpenDocument, 'balance' | 'withheld'>): string {
  const pph = toCents(d.withheld) ?? 0n
  const paid = toCents(absAmount(amount)) ?? 0n
  return pph > 0n && paid + pph === toCents(d.balance) ? fromCents(pph) : '0.00'
}

/** A page of statement lines (GET statement-lines?paged=1). */
export interface LinePage {
  items: LineView[] | null
  total: number
  limit: number
  offset: number
}

/** POST statement-imports?dry_run=1: what an import would do. */
export interface ImportPreview {
  dry_run: true
  file_name: string
  format: string
  header_row: number
  rows_read: number
  new: number
  duplicates: number
  skipped: number
  lines: Array<{ row: number; date: string; description: string; reference: string; amount: string; balance: string | null; duplicate: boolean }> | null
}

export interface LineView extends StatementLineRow {
  matches: Candidate[] | null
  suggestions: Suggestion[] | null
}

export interface StatementMapping {
  date: string
  description: string
  reference?: string
  amount?: string
  dc?: string
  debit?: string
  credit?: string
  balance?: string
  date_format?: string
  decimal_sep?: '' | ',' | '.'
  header_row?: number
  negate_amount?: boolean
}

export interface StatementFormats {
  formats: string[]
  profiles: Record<string, StatementMapping>
}

export interface ImportResult {
  id: string
  account_id: string
  file_name: string
  format: string
  rows_read: number
  rows_imported: number
  rows_duplicate: number
  skipped: number
  created_at: string
}

export interface Reconciliation {
  id: string
  business_id: string
  account_id: string
  statement_end_date: string
  statement_end_balance: string
  status: 'open' | 'completed'
  cleared_balance: string
  difference: string
  completed_at: string | null
  created_at: string
  updated_at: string
}

export interface ReconcileLine extends Candidate {
  cleared: boolean
  matched: boolean
}

export interface ReconcileView extends Reconciliation {
  previous_cleared_balance: string
  book_balance: string
  lines: ReconcileLine[] | null
}

export interface Transfer {
  id: string
  business_id: string
  number: string
  date: string
  from_account_id: string
  to_account_id: string
  amount: string
  fee: string
  fee_account_id: string | null
  memo: string
  voided_at: string | null
  created_at: string
  updated_at: string
}

export interface TransferRow extends Transfer {
  from_account: string
  to_account: string
}

export interface TransferInput {
  date: string
  from_account_id: string
  to_account_id: string
  amount: string
  fee: string
  fee_account_id: string | null
  memo: string
}

export type TxKind = 'receive' | 'spend'

export interface BankTransaction {
  id: string
  business_id: string
  kind: TxKind
  number: string
  date: string
  account_id: string
  contact_id: string | null
  memo: string
  total: string
  voided_at: string | null
  created_at: string
  updated_at: string
  /** List rows only. */
  contact_name?: string
  account_code?: string
  account_name?: string
}

export interface BankTransactionLine {
  id: string
  transaction_id: string
  line_no: number
  account_id: string
  description: string
  amount: string
}

export interface TxView extends BankTransaction {
  lines: BankTransactionLine[] | null
}

export interface TxInput {
  kind: TxKind
  date: string
  account_id: string
  contact_id: string | null
  memo: string
  lines: Array<{ account_id: string; description: string; amount: string }>
}

export type GiroStatus = 'held' | 'cleared' | 'bounced' | 'void'

export interface Giro {
  id: string
  business_id: string
  giro_number: string
  bank_name: string
  contact_id: string | null
  amount: string
  received_date: string
  due_date: string
  counter_account_id: string
  status: GiroStatus
  deposit_account_id: string | null
  cleared_date: string | null
  memo: string
  created_at: string
  updated_at: string
  contact_name?: string
  counter_account_code?: string
  counter_account_name?: string
  deposit_account_code?: string
  deposit_account_name?: string
}

export interface GiroInput {
  giro_number: string
  bank_name: string
  contact_id: string | null
  amount: string
  received_date: string
  due_date: string
  counter_account_id: string | null
  memo: string
}

// ---- query keys and hooks ----

export const bankKeys = {
  // Bank data moves with the ledger: under 'ledger' so a synced journal entry refreshes it.
  all: (id: string) => ['biz', id, 'ledger', 'bank'] as const,
  accounts: (id: string) => ['biz', id, 'ledger', 'bank', 'accounts'] as const,
  lines: (id: string, accountId: string, status: string) => ['biz', id, 'ledger', 'bank', 'lines', accountId, status] as const,
  book: (id: string, accountId: string) => ['biz', id, 'ledger', 'bank', 'book', accountId] as const,
  formats: ['bank', 'statement-formats'] as const,
  rules: (id: string) => ['biz', id, 'ledger', 'bank', 'rules'] as const,
  recs: (id: string, accountId: string) => ['biz', id, 'ledger', 'bank', 'recs', accountId] as const,
  rec: (id: string, recId: string) => ['biz', id, 'ledger', 'bank', 'rec', recId] as const,
  transfers: (id: string, from: string, to: string) => ['biz', id, 'ledger', 'bank', 'transfers', from, to] as const,
  txs: (id: string, from: string, to: string, kind: string) => ['biz', id, 'ledger', 'bank', 'txs', from, to, kind] as const,
  tx: (id: string, txId: string) => ['biz', id, 'ledger', 'bank', 'tx', txId] as const,
  giros: (id: string, status: string) => ['biz', id, 'ledger', 'bank', 'giros', status] as const,
}

export const useBankAccounts = (businessId: string) =>
  useQuery({ queryKey: bankKeys.accounts(businessId), queryFn: ({ signal }) => api.get<BankAccountSummary[]>(biz(businessId, '/bank-accounts'), undefined, signal) })

export const useStatementLines = (businessId: string, accountId: string, status = '') =>
  useQuery({
    queryKey: bankKeys.lines(businessId, accountId, status),
    queryFn: ({ signal }) => api.get<LineView[]>(biz(businessId, `/bank-accounts/${accountId}/statement-lines`), { status: status || undefined, limit: 1000 }, signal),
  })

/** Statement lines newest first, one page at a time. */
export const useStatementPage = (businessId: string, accountId: string, offset: number, limit = STATEMENT_PAGE) =>
  useQuery({
    queryKey: [...bankKeys.lines(businessId, accountId, ''), 'page', offset, limit],
    queryFn: ({ signal }) => api.get<LinePage>(biz(businessId, `/bank-accounts/${accountId}/statement-lines`), { paged: 1, order: 'desc', limit, offset }, signal),
    placeholderData: (prev) => prev,
  })

/** Lines per inbox page. */
export const STATEMENT_PAGE = 100

/** Range shown on a page ("1–100") and whether there are pages before and after. */
export function pageRange(offset: number, count: number, total: number): { from: number; to: number; prev: boolean; next: boolean } {
  return { from: count ? offset + 1 : 0, to: offset + count, prev: offset > 0, next: offset + count < total }
}

export const useBookLines = (businessId: string, accountId: string, enabled = true) =>
  useQuery({
    queryKey: bankKeys.book(businessId, accountId),
    queryFn: ({ signal }) => api.get<Candidate[]>(biz(businessId, `/bank-accounts/${accountId}/book-lines`), undefined, signal),
    enabled,
  })

export const useStatementFormats = (businessId: string) =>
  useQuery({ queryKey: bankKeys.formats, queryFn: ({ signal }) => api.get<StatementFormats>(biz(businessId, '/statement-formats'), undefined, signal), staleTime: Infinity })

export const useBankRules = (businessId: string) =>
  useQuery({ queryKey: bankKeys.rules(businessId), queryFn: ({ signal }) => api.get<BankRule[] | null>(biz(businessId, '/bank-rules'), undefined, signal) })

export const useReconciliations = (businessId: string, accountId: string) =>
  useQuery({
    queryKey: bankKeys.recs(businessId, accountId),
    queryFn: ({ signal }) => api.get<Reconciliation[] | null>(biz(businessId, '/bank-reconciliations'), { account_id: accountId }, signal),
  })

export const useReconciliation = (businessId: string, recId: string) =>
  useQuery({ queryKey: bankKeys.rec(businessId, recId), queryFn: ({ signal }) => api.get<ReconcileView>(biz(businessId, `/bank-reconciliations/${recId}`), undefined, signal) })

export const useTransfers = (businessId: string, from: string, to: string) =>
  useQuery({ queryKey: bankKeys.transfers(businessId, from, to), queryFn: ({ signal }) => api.get<TransferRow[]>(biz(businessId, '/bank-transfers'), { from, to }, signal) })

export const useBankTransactions = (businessId: string, from: string, to: string, kind = '') =>
  useQuery({
    queryKey: bankKeys.txs(businessId, from, to, kind),
    queryFn: ({ signal }) => api.get<BankTransaction[] | null>(biz(businessId, '/bank-transactions'), { from, to, kind: kind || undefined }, signal),
  })

export const useBankTransaction = (businessId: string, txId: string) =>
  useQuery({ queryKey: bankKeys.tx(businessId, txId), queryFn: ({ signal }) => api.get<TxView>(biz(businessId, `/bank-transactions/${txId}`), undefined, signal) })

export const useGiros = (businessId: string, status = '') =>
  useQuery({ queryKey: bankKeys.giros(businessId, status), queryFn: ({ signal }) => api.get<Giro[] | null>(biz(businessId, '/giros'), { status: status || undefined }, signal) })

// ---- helpers ----

const cents = (v: string | null | undefined) => toCents(v ?? '0') ?? 0n

export const isMoneyIn = (amount: string) => cents(amount) >= 0n

/** "-15000.00" → "15000.00" */
export function absAmount(amount: string): string {
  const c = cents(amount)
  return fromCents(c < 0n ? -c : c)
}

/** StatementLine state for a line status. */
export function lineState(status: StatementStatus): 'open' | 'matched' | 'skipped' {
  if (status === 'ignored') return 'skipped'
  if (status === 'matched' || status === 'created') return 'matched'
  return 'open'
}

/** StatementLine suggestion kind for an unmatched line's best suggestion. */
export function suggestionKind(s: Suggestion | undefined): 'match' | 'rule' | 'none' {
  if (!s) return 'none'
  return s.kind === 'rule' ? 'rule' : 'match'
}

/** Sorts statement lines newest first (the API answers oldest first). */
export function newestFirst<T extends Pick<StatementLineRow, 'date' | 'created_at' | 'id'>>(rows: T[]): T[] {
  return [...rows].sort((a, b) => b.date.localeCompare(a.date) || b.created_at.localeCompare(a.created_at) || b.id.localeCompare(a.id))
}

/**
 * Totals of a reconciliation session with the ticks as they are on screen:
 * cleared = previous cleared balance + ticked lines; difference = statement
 * end balance − cleared. Mirrors the server's refresh.
 */
export function reconcileTotals(previousCleared: string, statementEnd: string, lines: Array<{ amount: string; cleared: boolean }>): { cleared: string; difference: string; ticked: number } {
  let sum = cents(previousCleared)
  let ticked = 0
  for (const l of lines) {
    if (l.cleared) {
      sum += cents(l.amount)
      ticked++
    }
  }
  return { cleared: fromCents(sum), difference: fromCents(cents(statementEnd) - sum), ticked }
}

export const isZero = (v: string | null | undefined) => cents(v) === 0n

/** Badge tone for a giro status. */
export function giroTone(s: GiroStatus): 'warning' | 'positive' | 'negative' | 'faint' {
  switch (s) {
    case 'held':
      return 'warning'
    case 'cleared':
      return 'positive'
    case 'bounced':
      return 'negative'
    default:
      return 'faint'
  }
}

/** Split one CSV line, honouring double quotes. */
export function splitCsvLine(line: string, delim: string): string[] {
  const out: string[] = []
  let cur = ''
  let quoted = false
  for (let i = 0; i < line.length; i++) {
    const c = line[i]!
    if (quoted) {
      if (c === '"') {
        if (line[i + 1] === '"') {
          cur += '"'
          i++
        } else quoted = false
      } else cur += c
    } else if (c === '"') quoted = true
    else if (c === delim) {
      out.push(cur.trim())
      cur = ''
    } else cur += c
  }
  out.push(cur.trim())
  return out
}

/** The most likely delimiter of a CSV sample: the one giving the most columns consistently. */
export function guessDelimiter(lines: string[]): string {
  let best = ','
  let bestScore = 0
  for (const d of [',', ';', '\t', '|']) {
    const counts = lines.slice(0, 20).map((l) => splitCsvLine(l, d).length)
    const max = Math.max(0, ...counts)
    if (max < 2) continue
    const score = counts.filter((n) => n === max).length * max
    if (score > bestScore) {
      best = d
      bestScore = score
    }
  }
  return best
}

export interface CsvPreview {
  delimiter: string
  /** 1-based index of the guessed header row */
  headerRow: number
  header: string[]
  rows: string[][]
}

/**
 * A preview of a CSV statement for the column mapper: the header row (the
 * first row with the most non-empty cells, or headerRow when given) and up
 * to maxRows rows after it.
 */
export function parseCsvPreview(text: string, headerRow = 0, maxRows = 8): CsvPreview {
  const lines = text.replace(/^\uFEFF/, '').split(/\r?\n/).filter((l) => l.trim() !== '')
  if (lines.length === 0) return { delimiter: ',', headerRow: 1, header: [], rows: [] }
  const delimiter = guessDelimiter(lines)
  const cells = lines.map((l) => splitCsvLine(l, delimiter))
  let h = headerRow > 0 ? Math.min(headerRow, cells.length) - 1 : 0
  if (headerRow <= 0) {
    let best = -1
    cells.slice(0, 30).forEach((r, i) => {
      const filled = r.filter((c) => c !== '' && !/^[-+\d.,\s]+$/.test(c)).length
      if (filled > best) {
        best = filled
        h = i
      }
    })
  }
  return { delimiter, headerRow: h + 1, header: cells[h] ?? [], rows: cells.slice(h + 1, h + 1 + maxRows) }
}

/** Whether a mapping names enough columns to import: date, description and an amount (or debit and credit). */
export function mappingComplete(m: StatementMapping): boolean {
  return Boolean(m.date && m.description && (m.amount || (m.debit && m.credit)))
}

/** The mapping without empty fields, ready to send as JSON. */
export function cleanMapping(m: StatementMapping): StatementMapping {
  const out: StatementMapping = { date: m.date, description: m.description }
  for (const k of ['reference', 'amount', 'dc', 'debit', 'credit', 'balance', 'date_format', 'decimal_sep'] as const) {
    const v = m[k]
    if (v) out[k] = v as never
  }
  if (m.header_row && m.header_row > 0) out.header_row = m.header_row
  if (m.negate_amount) out.negate_amount = true
  return out
}

/** The tail of a bank account number for labels: "1234567890" → "•7890". */
export function accountTail(n: string): string {
  const d = n.replace(/\D/g, '')
  return d.length >= 4 ? `•${d.slice(-4)}` : ''
}

const sources = [
  'bank_transfer',
  'bank_receive',
  'bank_spend',
  'giro',
  'giro_clearing',
  'sales_payment',
  'sales_deposit',
  'purchase_payment',
  'purchase_deposit',
  'purchase_giro_clearing',
  'expense',
  'expense_payment',
  'reimbursement_payment',
  'manual',
  'opening_balance',
] as const
export type BankSourceKey = (typeof sources)[number] | 'other'

/** A journal source_type → i18n suffix (bank.source.<key>). */
export function bankSourceKey(s: string): BankSourceKey {
  return (sources as readonly string[]).includes(s) ? (s as BankSourceKey) : 'other'
}
