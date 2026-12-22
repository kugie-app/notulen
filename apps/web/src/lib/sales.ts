import { useQuery } from '@tanstack/react-query'
import type { TFunction } from '@notulen/i18n'
import { formatIDR, fromCents, sumAmounts, toCents, type BadgeStatus, type BadgeTone } from '@notulen/ui'
import { api, biz, type Query } from './api'
import type { CalcDiscount, CalcRequest, TaxAmount } from './tax'

// Sales (PRO-2000, PRO-1994): quotes, orders, deliveries, invoices,
// customer payments, deposits, returns and "Saya sudah bayar" claims.
// Shapes follow apps/api/internal/sales. Amounts and quantities are decimal strings.

export interface SalesLine {
  id: string
  item_id: string | null
  description: string
  qty: string
  unit_id: string | null
  base_qty: string
  unit_price: string
  discount: CalcDiscount
  tax_ids: string[] | null
  tax_group_id: string | null
  account_id: string | null
  warehouse_id: string | null
  gross: string
  line_discount: string
  doc_discount: string
  net: string
  dpp: string
  other_dpp: string
  ppn: string
  ppnbm: string
  total: string
  taxes: TaxAmount[] | null
  cost: string
  quote_line_id: string | null
  order_line_id: string | null
  delivery_line_id: string | null
  invoice_line_id: string | null
}

export interface SalesTotals {
  subtotal: string
  discount_total: string
  dpp: string
  other_dpp: string
  ppn: string
  ppnbm: string
  total: string
  withholding: string
  amount_due: string
  taxes: TaxAmount[] | null
}

/** The header every priced document (quote, order, invoice) shares. */
export interface SalesDoc extends SalesTotals {
  id: string
  number: string
  date: string
  contact_id: string
  contact_name: string
  reference: string
  notes: string
  terms: string
  salesperson_id: string | null
  warehouse_id: string | null
  prices_include_tax: boolean | null
  transaction_type: string
  transaction_code: string
  discount: CalcDiscount
  lines: SalesLine[] | null
}

export type InvoiceStatus = 'draft' | 'unpaid' | 'partial' | 'overdue' | 'awaiting_bank' | 'paid' | 'void'
export const INVOICE_STATUSES: InvoiceStatus[] = ['draft', 'unpaid', 'partial', 'overdue', 'awaiting_bank', 'paid', 'void']

export interface Invoice extends SalesDoc {
  due_date: string
  payment_terms_days: number | null
  order_id: string | null
  delivery_id: string | null
  faktur_number: string
  faktur_date: string | null
  faktur_status: string
  replaces_invoice_id: string | null
  buyer_name: string
  buyer_tax_id_type: string
  buyer_tax_id_number: string
  buyer_nitku: string
  buyer_address: string
  buyer_email: string
  state: 'draft' | 'posted' | 'void'
  status: InvoiceStatus
  paid_amount: string
  balance: string
  public_url?: string
  first_viewed_at: string | null
  last_sent_at: string | null
  /** Payments, applied down payments, returns and pending claims (GET /invoices/{id}). */
  settlements?: InvoiceSettlement[]
  /** Emails about the invoice, oldest first (GET /invoices/{id}). */
  emails?: InvoiceEmail[]
}

export interface InvoiceEmail {
  id: string
  kind: 'invoice' | 'reminder' | 'receipt'
  to: string[] | null
  status: 'queued' | 'sent' | 'failed'
  error: string
  created_at: string
  sent_at: string | null
  /** Sent by the reminder schedule */
  automatic: boolean
}

/** One thing that paid (or may pay) an invoice. id is the document to open. */
export interface InvoiceSettlement {
  type: 'payment' | 'deposit' | 'return' | 'claim'
  id: string
  application_id?: string
  number: string
  date: string
  amount: string
  withholding: string
  withholding_base: string
  /** posted or void; claims: pending */
  state: string
}

/** A history line of an invoice. */
export interface SettlementEvent {
  date: string
  title: string
  detail?: string
  to?: { kind: 'payment' | 'return' | 'deposit'; id: string }
  done: boolean
  /** Something went wrong; shown in red */
  failed?: boolean
}

/** History lines for the emails about an invoice. */
export function emailEvents(emails: InvoiceEmail[] | undefined, t: TFunction): SettlementEvent[] {
  return (emails ?? []).map((e) => ({
    date: e.sent_at ?? e.created_at,
    title: t(e.kind === 'reminder' ? (e.automatic ? 'sales.history.email.autoReminder' : 'sales.history.email.reminder') : e.kind === 'receipt' ? 'sales.history.email.receipt' : 'sales.history.sent'),
    detail: [(e.to ?? []).join(', '), e.status === 'failed' ? t('sales.history.email.failed') : e.status === 'queued' ? t('sales.history.email.queued') : ''].filter(Boolean).join(' · '),
    done: e.status === 'sent',
    failed: e.status === 'failed',
  }))
}

/** History lines for an invoice's settlements (void ones are kept and marked). */
export function settlementEvents(settlements: InvoiceSettlement[] | undefined, t: TFunction): SettlementEvent[] {
  return (settlements ?? []).map((s) => {
    const amount = formatIDR(s.amount)
    const voided = s.state === 'void'
    const detail = voided ? t('sales.status.void') : undefined
    switch (s.type) {
      case 'payment':
        return {
          date: s.date,
          title: t('sales.history.payment', { amount, number: s.number }),
          detail: detail ?? ((toCents(s.withholding || '0') ?? 0n) > 0n ? t('sales.history.withheld', { amount: formatIDR(s.withholding) }) : undefined),
          to: { kind: 'payment', id: s.id },
          done: !voided,
        }
      case 'deposit':
        return { date: s.date, title: t('sales.history.deposit', { amount, number: s.number }), detail, to: { kind: 'deposit', id: s.id }, done: !voided }
      case 'return':
        return { date: s.date, title: t('sales.history.return', { amount, number: s.number }), detail, to: { kind: 'return', id: s.id }, done: !voided }
      default:
        return { date: s.date, title: t('sales.history.claim', { amount }), done: false }
    }
  })
}

/**
 * The PPh base still open on an invoice: its DPP less the bases already
 * withheld on live payments (never below zero).
 */
export function pphBaseLeft(dpp: string, settlements: InvoiceSettlement[] | undefined): string {
  const used = sumAmounts((settlements ?? []).filter((s) => s.type === 'payment' && s.state === 'posted').map((s) => s.withholding_base || '0'))
  const left = (toCents(dpp) ?? 0n) - (toCents(used) ?? 0n)
  return fromCents(left > 0n ? left : 0n)
}

export interface InvoiceRow {
  id: string
  number: string
  date: string
  due_date: string
  contact_id: string
  contact_name: string
  reference: string
  dpp?: string
  ppn?: string
  total: string
  paid_amount: string
  balance: string
  state: string
  status: InvoiceStatus
  faktur_number: string
}

export interface Quote extends SalesDoc {
  expiry_date: string | null
  state: 'open' | 'accepted' | 'declined' | 'void'
  status: string
  /** How much of each line was ordered or invoiced (used) and what is left. */
  progress?: RemainingLine[] | null
}

/** GET /sales/quotes/{id} and /sales/deliveries/{id}: per-line progress. */
export interface RemainingLine {
  line_id: string
  qty: string
  used: string
  remaining: string
}

/** True when a decimal string is above zero. */
export function isPositiveQty(v: string | null | undefined): boolean {
  if (!v) return false
  const s = v.trim()
  return !s.startsWith('-') && /[1-9]/.test(s)
}

/**
 * The lines a conversion can still take, with what is left of each, from a
 * document's per-line progress. Without progress every line is offered
 * with an unknown remaining quantity.
 */
export function convertSources<L extends { id: string }>(lines: L[] | null | undefined, progress: RemainingLine[] | null | undefined): Array<{ line: L; remaining: string | null }> {
  const all = lines ?? []
  if (!progress) return all.map((line) => ({ line, remaining: null }))
  const left = new Map(progress.map((p) => [p.line_id, p.remaining]))
  return all.filter((l) => isPositiveQty(left.get(l.id))).map((line) => ({ line, remaining: left.get(line.id) ?? null }))
}

export interface LineProgress {
  line_id: string
  qty: string
  delivered: string
  invoiced: string
  remaining_to_ship: string
  delivered_not_invoiced: string
}

export interface Order extends SalesDoc {
  quote_id: string | null
  expected_date: string | null
  state: 'open' | 'closed' | 'void'
  status: string
  progress: LineProgress[] | null
}

export interface DocRow {
  id: string
  number: string
  date: string
  contact_id: string
  contact_name: string
  reference: string
  total: string
  state: string
  status: string
}

export interface Delivery {
  id: string
  number: string
  date: string
  contact_id: string
  contact_name: string
  order_id: string | null
  warehouse_id: string | null
  reference: string
  notes: string
  shipping_address: string
  carrier: string
  tracking_number: string
  state: 'posted' | 'void'
  status: string
  lines: SalesLine[] | null
  /** How much of each line was invoiced (used) and what is left. */
  progress?: RemainingLine[] | null
}

export interface DeliveryRow {
  id: string
  number: string
  date: string
  contact_id: string
  contact_name: string
  order_id: string | null
  reference: string
  state: string
}

export interface Withholding {
  id?: string
  tax_id: string | null
  kind: string
  rate: string
  base: string
  amount: string
  account_id?: string
  slip_number: string
  slip_date: string | null
}

export interface PaymentLine {
  id?: string
  invoice_id: string
  invoice_number?: string
  amount: string
  withholding?: string
  withholdings: Withholding[] | null
}

export const PAYMENT_METHODS = ['bank_transfer', 'cash', 'qris', 'virtual_account', 'ewallet', 'debit_card', 'credit_card', 'edc', 'cheque', 'giro', 'other'] as const
export type PaymentMethod = (typeof PAYMENT_METHODS)[number]

export interface Payment {
  id: string
  number: string
  date: string
  contact_id: string
  contact_name: string
  account_id: string | null
  payment_method: PaymentMethod
  amount: string | null
  applied: string
  withholding: string
  bank_charges: string
  overpayment: string
  deposit_id: string | null
  reference: string
  notes: string
  state: 'posted' | 'void'
  lines: PaymentLine[] | null
}

export interface PaymentRow {
  id: string
  number: string
  date: string
  contact_id: string
  contact_name: string
  payment_method: PaymentMethod
  amount: string
  applied: string
  withholding: string
  overpayment: string
  state: string
}

/** Body of POST /sales/payments. */
export interface PaymentInput {
  date: string
  contact_id: string
  account_id: string | null
  payment_method: PaymentMethod
  amount: string | null
  bank_charges: string
  reference: string
  notes: string
  lines: Array<{ invoice_id: string; amount: string; withholdings: Withholding[] }>
  send_receipt: boolean
}

export interface DepositApplication {
  id: string
  invoice_id: string
  invoice_number: string
  date: string
  amount: string
  state: string
}

export interface Deposit {
  id: string
  number: string
  date: string
  contact_id: string
  contact_name: string
  account_id: string | null
  payment_id: string | null
  return_id: string | null
  amount: string
  applied: string
  balance: string
  notes: string
  state: 'posted' | 'void'
  applications: DepositApplication[] | null
}

export interface SalesReturn {
  id: string
  number: string
  date: string
  invoice_id: string
  invoice_number: string
  contact_id: string
  contact_name: string
  warehouse_id: string | null
  reason: string
  refund_account_id: string | null
  dpp: string
  ppn: string
  ppnbm: string
  total: string
  ar_amount: string
  refund_amount: string
  credit_amount: string
  state: 'posted' | 'void'
  lines: SalesLine[] | null
}

export interface ReturnRow {
  id: string
  number: string
  date: string
  invoice_id: string
  invoice_number: string
  contact_id: string
  contact_name: string
  total: string
  state: string
}

export interface ReturnInput {
  date: string
  invoice_id: string
  warehouse_id: string | null
  reason: string
  refund_account_id: string | null
  items: Array<{ invoice_line_id: string; qty: string; restock: boolean }>
}

export type ClaimStatus = 'pending' | 'accepted' | 'rejected'

export interface PaymentClaim {
  id: string
  invoice_id: string
  invoice_number: string
  contact_name: string
  payer_name: string
  amount: string
  paid_date: string
  note: string
  has_proof: boolean
  status: ClaimStatus
  payment_id: string | null
  reject_reason: string
  created_at: string
}

export interface SendInvoiceRequest {
  to: string[]
  cc: string[]
  subject: string
  message: string
  attach_pdf: boolean
}

export interface SendInvoiceResult {
  email_log_id: string
  to: string[]
  public_url: string
}

export interface ConvertRequest {
  date: string
  lines: Array<{ source_line_id: string; qty: string }>
  reference?: string
  notes?: string
  draft?: boolean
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

// ---- query keys and hooks ----

export type ListFilter = { q?: string; contact_id?: string; from?: string; to?: string; status?: string; overdue?: boolean; limit?: number }

/**
 * Everything sales sits under ['biz', id, 'sales'] so a save refreshes every
 * list at once; ledger-derived figures (balances, statements) live under
 * 'ledger' and refresh when a journal entry syncs in.
 */
export const salesKeys = {
  all: (id: string) => ['biz', id, 'sales'] as const,
  list: (id: string, kind: string, f: ListFilter = {}) => ['biz', id, 'sales', kind, 'list', f] as const,
  one: (id: string, kind: string, docId: string) => ['biz', id, 'sales', kind, 'one', docId] as const,
  claims: (id: string, status: string) => ['biz', id, 'sales', 'claims', status] as const,
  attachments: (id: string, entity: string, entityId: string) => ['biz', id, 'attachments', entity, entityId] as const,
  statement: (id: string, contactId: string, from: string, to: string) => ['biz', id, 'ledger', 'statement', contactId, from, to] as const,
}

const listQuery = (f: ListFilter): Query => ({
  q: f.q?.trim() || undefined,
  contact_id: f.contact_id,
  from: f.from,
  to: f.to,
  status: f.status,
  overdue: f.overdue ? 'true' : undefined,
  limit: f.limit ?? 500,
})

function useList<T>(businessId: string, kind: string, path: string, f: ListFilter, enabled = true) {
  return useQuery({
    queryKey: salesKeys.list(businessId, kind, f),
    queryFn: ({ signal }) => api.get<T[]>(biz(businessId, path), listQuery(f), signal),
    placeholderData: (prev) => prev,
    enabled,
  })
}

function useOne<T>(businessId: string, kind: string, path: string, docId: string | undefined, refresh?: (data: T | undefined) => number | false) {
  return useQuery({
    queryKey: salesKeys.one(businessId, kind, docId ?? ''),
    queryFn: ({ signal }) => api.get<T>(biz(businessId, `${path}/${docId}`), undefined, signal),
    enabled: Boolean(docId),
    refetchInterval: refresh && ((q) => refresh(q.state.data as T | undefined)),
  })
}

export const useInvoices = (b: string, f: ListFilter = {}, enabled = true) => useList<InvoiceRow>(b, 'invoices', '/sales/invoices', f, enabled)
/** An invoice. Refreshed while an email just queued is still being sent. */
export const useInvoice = (b: string, id: string | undefined) =>
  useOne<Invoice>(b, 'invoices', '/sales/invoices', id, (inv) => (inv?.emails?.some((e) => e.status === 'queued' && Date.now() - Date.parse(e.created_at) < 120_000) ? 3000 : false))
export const useQuotes = (b: string, f: ListFilter = {}) => useList<DocRow>(b, 'quotes', '/sales/quotes', f)
export const useQuote = (b: string, id: string | undefined) => useOne<Quote>(b, 'quotes', '/sales/quotes', id)
export const useOrders = (b: string, f: ListFilter = {}) => useList<DocRow>(b, 'orders', '/sales/orders', f)
export const useOrder = (b: string, id: string | undefined) => useOne<Order>(b, 'orders', '/sales/orders', id)
export const useDeliveries = (b: string, f: ListFilter = {}) => useList<DeliveryRow>(b, 'deliveries', '/sales/deliveries', f)
export const useDelivery = (b: string, id: string | undefined) => useOne<Delivery>(b, 'deliveries', '/sales/deliveries', id)
export const usePayments = (b: string, f: ListFilter = {}) => useList<PaymentRow>(b, 'payments', '/sales/payments', f)
export const usePayment = (b: string, id: string | undefined) => useOne<Payment>(b, 'payments', '/sales/payments', id)
export const useReturns = (b: string, f: ListFilter = {}) => useList<ReturnRow>(b, 'returns', '/sales/returns', f)
export const useReturn = (b: string, id: string | undefined) => useOne<SalesReturn>(b, 'returns', '/sales/returns', id)
export const useDeposit = (b: string, id: string | undefined) => useOne<Deposit>(b, 'deposits', '/sales/deposits', id)

export const useDeposits = (b: string, f: { contact_id?: string; open?: boolean; q?: string } = {}, enabled = true) =>
  useQuery({
    queryKey: salesKeys.list(b, 'deposits', { contact_id: f.contact_id, status: f.open ? 'open' : undefined, q: f.q || undefined }),
    queryFn: ({ signal }) => api.get<Deposit[]>(biz(b, '/sales/deposits'), { contact_id: f.contact_id, open: f.open ? 'true' : undefined, q: f.q || undefined }, signal),
    enabled,
  })

export const useClaims = (b: string, status: '' | ClaimStatus = '', enabled = true) =>
  useQuery({
    queryKey: salesKeys.claims(b, status),
    queryFn: ({ signal }) => api.get<PaymentClaim[]>(biz(b, '/sales/payment-claims'), { status: status || undefined }, signal),
    enabled,
  })

export const useAttachments = (b: string, entity: string, entityId: string) =>
  useQuery({
    queryKey: salesKeys.attachments(b, entity, entityId),
    queryFn: ({ signal }) => api.get<Attachment[]>(biz(b, '/attachments'), { entity, entity_id: entityId }, signal),
  })

// ---- status mapping ----

/** The list tabs of the invoice screen. "unpaid" covers unpaid and partly paid. */
export type InvoiceTab = 'all' | 'draft' | 'unpaid' | 'overdue' | 'awaiting_bank' | 'paid' | 'void'
export const INVOICE_TABS: InvoiceTab[] = ['all', 'draft', 'unpaid', 'overdue', 'awaiting_bank', 'paid', 'void']

export function matchesInvoiceTab(status: InvoiceStatus, tab: InvoiceTab): boolean {
  if (tab === 'all') return true
  if (tab === 'unpaid') return status === 'unpaid' || status === 'partial'
  return status === tab
}

/** The Paper Badge for an invoice status. awaiting_bank is the dashed "claimed" badge. */
export function invoiceBadge(status: string): { status?: BadgeStatus; tone?: BadgeTone } {
  switch (status) {
    case 'paid':
      return { status: 'paid' }
    case 'overdue':
      return { status: 'overdue' }
    case 'draft':
      return { status: 'draft' }
    case 'awaiting_bank':
      return { status: 'claimed' }
    case 'partial':
      return { status: 'due' }
    case 'void':
      return { tone: 'faint' }
    default:
      return { status: 'sent' }
  }
}

/** Badge tone for quote, order, delivery, payment, deposit and return states. */
export function docTone(status: string): BadgeTone {
  switch (status) {
    case 'accepted':
    case 'invoiced':
    case 'delivered':
    case 'ordered':
    case 'posted':
    case 'closed':
      return 'positive'
    case 'partially_delivered':
    case 'partially_invoiced':
    case 'partially_ordered':
    case 'pending':
      return 'warning'
    case 'declined':
    case 'rejected':
      return 'negative'
    case 'void':
      return 'faint'
    default:
      return 'ink'
  }
}

// ---- editor model ----

/** A line in the document editor, before the server computes it. */
export interface EditorLine {
  key: string
  id?: string
  item_id: string | null
  description: string
  qty: string
  unit_id: string | null
  unit_price: string
  discount: CalcDiscount
  tax_ids: string[]
  tax_group_id: string | null
  account_id: string | null
  warehouse_id: string | null
  quote_line_id: string | null
  order_line_id: string | null
  delivery_line_id: string | null
}

export function newLine(): EditorLine {
  return {
    key: crypto.randomUUID(),
    item_id: null,
    description: '',
    qty: '1',
    unit_id: null,
    unit_price: '',
    discount: { percent: '0', amount: '0' },
    tax_ids: [],
    tax_group_id: null,
    account_id: null,
    warehouse_id: null,
    quote_line_id: null,
    order_line_id: null,
    delivery_line_id: null,
  }
}

export function lineFromSaved(l: SalesLine): EditorLine {
  return {
    key: l.id,
    id: l.id,
    item_id: l.item_id,
    description: l.description,
    qty: l.qty,
    unit_id: l.unit_id,
    unit_price: l.unit_price,
    discount: { percent: l.discount?.percent ?? '0', amount: l.discount?.amount ?? '0' },
    tax_ids: l.tax_ids ?? [],
    tax_group_id: l.tax_group_id,
    account_id: l.account_id,
    warehouse_id: l.warehouse_id,
    quote_line_id: l.quote_line_id,
    order_line_id: l.order_line_id,
    delivery_line_id: l.delivery_line_id,
  }
}

/** A line counts once it has an item or a description. Blank rows are dropped on save. */
export function isBlankLine(l: EditorLine): boolean {
  return !l.item_id && l.description.trim() === ''
}

const num = (v: string, fallback = '0') => (v.trim() === '' ? fallback : v)

/** Lines for the API: ids kept so later documents' links stay valid; taxes always explicit. */
export function linesForApi(lines: EditorLine[]) {
  return lines
    .filter((l) => !isBlankLine(l))
    .map((l) => ({
      ...(l.id ? { id: l.id } : {}),
      item_id: l.item_id,
      description: l.description,
      qty: num(l.qty),
      unit_id: l.unit_id,
      unit_price: num(l.unit_price),
      discount: { percent: num(l.discount.percent), amount: num(l.discount.amount) },
      tax_ids: l.tax_ids,
      tax_group_id: l.tax_group_id,
      account_id: l.account_id,
      warehouse_id: l.warehouse_id,
      quote_line_id: l.quote_line_id,
      order_line_id: l.order_line_id,
      delivery_line_id: l.delivery_line_id,
    }))
}

/**
 * The POST /tax/calculate body for the editor's live totals: the same lines,
 * taxes, discount, code and inclusive flag the server will post. Returns null
 * while nothing can be calculated (no usable line or a bad number), so the
 * preview keeps its last good answer instead of flashing an error.
 */
export function calcRequest(doc: { date: string; prices_include_tax: boolean; transaction_code: string; discount: CalcDiscount }, lines: EditorLine[]): CalcRequest | null {
  const used = lines.filter((l) => !isBlankLine(l))
  if (used.length === 0 || !doc.date) return null
  const ok = (v: string) => v.trim() === '' || toCents(v) !== null
  for (const l of used) {
    if (!ok(l.qty) || !ok(l.unit_price) || !ok(l.discount.percent) || !ok(l.discount.amount)) return null
    if ((toCents(num(l.qty)) ?? 0n) <= 0n) return null
  }
  if (!ok(doc.discount.percent) || !ok(doc.discount.amount)) return null
  return {
    date: doc.date,
    prices_include_tax: doc.prices_include_tax,
    transaction_code: doc.transaction_code,
    discount: { percent: num(doc.discount.percent), amount: num(doc.discount.amount) },
    lines: used.map((l) => ({
      qty: num(l.qty),
      unit_price: num(l.unit_price),
      discount: { percent: num(l.discount.percent), amount: num(l.discount.amount) },
      tax_ids: l.tax_ids,
      tax_group_id: l.tax_group_id,
    })),
  }
}

/**
 * A rough line amount for the row while the server answer is on its way:
 * qty × price minus the line discount, exclusive of tax. Exact in cents
 * (quantities to 4 places are rounded half up to the cent).
 */
export function roughLineAmount(qty: string, price: string, d: CalcDiscount): string {
  const q = toQty(qty)
  const p = toCents(price.trim() === '' ? '0' : price) ?? 0n
  // q is qty × 10000
  let gross = (q * p + 5000n) / 10000n
  const pct = toCents(d.percent.trim() === '' ? '0' : d.percent) ?? 0n // percent × 100
  if (pct > 0n) gross -= (gross * pct + 5000n) / 10000n
  else gross -= toCents(d.amount.trim() === '' ? '0' : d.amount) ?? 0n
  return fromCents(gross)
}

function toQty(v: string): bigint {
  const m = /^(-)?(\d*)(?:\.(\d*))?$/.exec(v.trim())
  if (!m || (m[2] === '' && (m[3] ?? '') === '')) return 0n
  const frac = ((m[3] ?? '') + '0000').slice(0, 4)
  const q = BigInt(m[2] || '0') * 10000n + BigInt(frac)
  return m[1] ? -q : q
}

/** "YYYY-MM-DD" plus n days. */
export function addDays(date: string, days: number): string {
  const [y = 1970, m = 1, d = 1] = date.split('-').map(Number)
  const dt = new Date(Date.UTC(y, m - 1, d + days))
  return dt.toISOString().slice(0, 10)
}

/** Whole days from a to b (b − a). */
export function daysBetween(a: string, b: string): number {
  const p = (s: string) => {
    const [y = 1970, m = 1, d = 1] = s.split('-').map(Number)
    return Date.UTC(y, m - 1, d)
  }
  return Math.round((p(b) - p(a)) / 86_400_000)
}

/** Sum of a field over rows, exact. */
export function sumField<T>(rows: T[], f: (r: T) => string | null | undefined): string {
  return sumAmounts(rows.map(f))
}

/** The public page URL of an invoice token: this app's origin + /i/<token>. */
export function publicInvoiceUrl(origin: string, token: string): string {
  return `${origin.replace(/\/$/, '')}/i/${token}`
}

/** The token at the end of a public URL the API returns (…/i/<token>). */
export function tokenFromPublicUrl(url: string | undefined | null): string {
  if (!url) return ''
  const m = /\/i\/([^/?#]+)/.exec(url)
  return m?.[1] ?? ''
}

/**
 * How much of a payment amount goes to each open invoice, oldest first,
 * until the amount runs out. Returns invoice id → amount (decimal strings).
 */
export function allocate(amount: string, invoices: Array<{ id: string; balance: string }>): Map<string, string> {
  let left = toCents(amount) ?? 0n
  const out = new Map<string, string>()
  for (const inv of invoices) {
    const bal = toCents(inv.balance) ?? 0n
    const take = left <= 0n ? 0n : left < bal ? left : bal
    out.set(inv.id, fromCents(take))
    left -= take
  }
  return out
}

/** PPh withheld on a base at a percent rate, truncated to whole rupiah like the server (floor(base × rate)). */
export function withholdingAmount(base: string, ratePercent: string): string {
  const b = toCents(base) ?? 0n // base × 100
  const r = toCents(ratePercent) ?? 0n // rate × 100
  const cents = (b * r) / 10000n // base × rate / 100, in cents
  return fromCents((cents / 100n) * 100n)
}
