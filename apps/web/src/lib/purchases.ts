import { useQuery } from '@tanstack/react-query'
import { fromCents, toCents, type BadgeTone } from '@notulen/ui'
import { api, biz, type Query } from './api'
import type { TaxAmount } from './tax'

// Purchases (PRO-2001): orders, goods receipts, bills, payments, down
// payments, returns, invoice exchanges and PPh withheld. Amounts are decimal
// strings, dates YYYY-MM-DD (null when empty).

export type PurchaseKind =
  | 'purchase-orders'
  | 'goods-receipts'
  | 'purchase-bills'
  | 'purchase-payments'
  | 'purchase-deposits'
  | 'purchase-returns'
  | 'invoice-exchanges'

export interface Discount {
  percent: string
  amount: string
}

export const noDiscount = (): Discount => ({ percent: '0', amount: '0' })

/** A row of any purchase document list. */
export interface DocRow {
  id: string
  number: string
  date: string
  due_date?: string | null
  supplier_id: string
  supplier_name: string
  /** Supplier's reference: invoice number, return note, memo… */
  reference: string
  status: string
  total: string
  /** Bills: what is still owed. Deposits: what is left. */
  balance?: string | null
  /** Bills: tax base, PPN and whether that PPN is creditable. */
  dpp?: string | null
  ppn?: string | null
  ppn_creditable?: boolean | null
}

export interface OrderLine {
  id?: string
  item_id: string | null
  account_id: string | null
  description: string
  qty: string
  unit_id: string | null
  base_qty?: string
  unit_price: string
  discount: Discount
  tax_ids: string[]
  tax_group_id?: string | null
  dpp?: string
  ppn?: string
  ppnbm?: string
  total?: string
  unit_cost?: string
  qty_received?: string
  qty_billed?: string
}

export interface Order {
  id: string
  number: string
  date: string
  expected_date: string | null
  supplier_id: string
  supplier_name: string
  supplier_ref: string
  warehouse_id: string | null
  prices_include_tax: boolean | null
  transaction_code: string
  discount: Discount
  subtotal: string
  discount_total: string
  dpp: string
  ppn: string
  ppnbm: string
  total: string
  status: string
  memo: string
  lines: OrderLine[]
  /** The approved request it came from, and the total it may not go above */
  request_id?: string | null
  approved_total?: string | null
}

export interface ReceiptLine {
  id?: string
  order_line_id: string | null
  item_id: string
  description: string
  qty: string
  unit_id: string | null
  base_qty?: string
  unit_cost: string
  total?: string
  /** Billed so far, in the line's unit. */
  qty_billed?: string
  value_billed?: string
  /** Response only: billed and still to bill, in base units and in the line's unit. */
  base_qty_billed?: string
  qty_unbilled?: string
  base_qty_unbilled?: string
}

export interface Receipt {
  id: string
  number: string
  date: string
  supplier_id: string
  supplier_name: string
  order_id: string | null
  warehouse_id: string
  supplier_ref: string
  total: string
  status: string
  memo: string
  lines: ReceiptLine[]
}

export type BillLineType = 'item' | 'account' | 'asset'

export interface BillLine {
  id?: string
  line_type: BillLineType
  item_id: string | null
  account_id: string | null
  asset_category_id: string | null
  asset_name: string
  asset_id?: string | null
  order_line_id: string | null
  receipt_line_id: string | null
  description: string
  qty: string
  unit_id: string | null
  base_qty?: string
  unit_price: string
  discount: Discount
  tax_ids: string[]
  tax_group_id?: string | null
  dpp?: string
  ppn?: string
  ppnbm?: string
  total?: string
  cost?: string
  grni_amount?: string
  qty_returned?: string
}

export interface Withholding {
  id?: string
  bill_id?: string
  tax_id: string
  kind?: string
  object_code?: string
  object_name?: string
  rate?: string
  base?: string
  amount?: string
  slip_number: string
  slip_date: string | null
}

export interface Bill {
  id: string
  number: string
  date: string
  due_date: string | null
  supplier_id: string
  supplier_name: string
  supplier_invoice_number: string
  order_id: string | null
  warehouse_id: string | null
  prices_include_tax: boolean | null
  transaction_type: string
  transaction_code: string
  tax_invoice_number: string
  tax_invoice_date: string | null
  ppn_creditable: boolean | null
  discount: Discount
  subtotal: string
  discount_total: string
  dpp: string
  other_dpp: string
  ppn: string
  ppnbm: string
  total: string
  withholding: string
  amount_due: string
  paid: string
  credited: string
  balance: string
  status: string
  memo: string
  lines: BillLine[]
  taxes: TaxAmount[] | null
  withholdings: Withholding[] | null
  /** Payments, down payments and returns on the bill (response only). */
  settlements?: BillSettlement[]
}

/** One thing that settled a bill. id is the document to open. */
export interface BillSettlement {
  type: 'payment' | 'deposit' | 'return'
  id: string
  application_id?: string
  number: string
  date: string
  /** Cleared on the bill, early-payment discount included. */
  amount: string
  discount: string
  /** PPh withheld by the payment, included in amount. */
  withheld: string
  state: 'posted' | 'void' | string
}

/** PPN masukan in a list of bill rows: live bills whose PPN is creditable. */
export function creditablePpn(rows: Array<Pick<DocRow, 'status' | 'ppn' | 'ppn_creditable'>>): string {
  return sumMoney(rows.filter((r) => r.status !== 'void' && r.ppn_creditable !== false).map((r) => r.ppn ?? '0'))
}

export interface WithholdingRow extends Withholding {
  id: string
  date: string
  bill_number: string
  supplier_id: string
  supplier_name: string
  supplier_npwp: string
}

export interface Allocation {
  bill_id: string
  bill_number?: string
  amount: string
  discount: string
  /** PPh withheld when paying; it settles the bill on top of amount. */
  withheld?: string
  withholdings?: Withholding[] | null
}

export type PaymentMethod = 'cash' | 'bank_transfer' | 'giro' | 'cheque' | 'credit_card' | 'other'
export const PAYMENT_METHODS: PaymentMethod[] = ['bank_transfer', 'cash', 'giro', 'cheque', 'credit_card', 'other']
export const isGiro = (m: string) => m === 'giro' || m === 'cheque'

export interface Payment {
  id: string
  number: string
  date: string
  supplier_id: string
  supplier_name: string
  account_id: string
  method: PaymentMethod
  giro_number: string
  giro_due_date: string | null
  giro_cleared_date: string | null
  amount: string
  bank_charges: string
  allocated: string
  discount: string
  withheld: string
  overpayment: string
  deposit_id: string | null
  reference: string
  memo: string
  status: string
  allocations: Allocation[] | null
}

export interface DepositApplication {
  id: string
  deposit_id: string
  bill_id: string
  bill_number: string
  date: string
  amount: string
}

export interface Deposit {
  id: string
  number: string
  date: string
  supplier_id: string
  supplier_name: string
  account_id: string | null
  payment_id: string | null
  return_id: string | null
  amount: string
  applied: string
  remaining: string
  reference: string
  memo: string
  status: string
  applications: DepositApplication[] | null
}

export interface ReturnLine {
  id?: string
  bill_line_id: string
  item_id?: string | null
  description: string
  qty: string
  base_qty?: string
  dpp?: string
  ppn?: string
  total?: string
  cost?: string
}

export interface PurchaseReturn {
  id: string
  number: string
  date: string
  supplier_id: string
  supplier_name: string
  bill_id: string
  bill_number: string
  warehouse_id: string | null
  return_note_number: string
  dpp: string
  ppn: string
  total: string
  applied_to_bill: string
  deposit_id: string | null
  memo: string
  status: string
  lines: ReturnLine[] | null
}

export interface ExchangeBill {
  bill_id: string
  number: string
  supplier_invoice_number: string
  date: string
  due_date: string | null
  amount: string
  balance: string
  status: string
}

export type ExchangeStatus = 'open' | 'scheduled' | 'paid' | 'cancelled'
export const EXCHANGE_STATUSES: ExchangeStatus[] = ['open', 'scheduled', 'paid', 'cancelled']

export interface Exchange {
  id: string
  number: string
  date: string
  supplier_id: string
  supplier_name: string
  planned_payment_date: string | null
  total: string
  status: ExchangeStatus
  memo: string
  bills: ExchangeBill[] | null
  all_paid: boolean
}

// ---- queries ----

export const purKeys = {
  all: (id: string) => ['biz', id, 'purchases'] as const,
  list: (id: string, kind: PurchaseKind, filter: Query) => ['biz', id, 'purchases', kind, 'list', filter] as const,
  doc: (id: string, kind: PurchaseKind, docId: string) => ['biz', id, 'purchases', kind, 'doc', docId] as const,
  withholdings: (id: string, filter: Query) => ['biz', id, 'purchases', 'withholdings', filter] as const,
  statement: (id: string, supplierId: string, from: string, to: string, lang: string) => ['biz', id, 'ledger', 'supplier-statement', supplierId, from, to, lang] as const,
}

export interface ListFilter {
  from?: string
  to?: string
  supplier_id?: string
  status?: string
  q?: string
  unpaid?: boolean
}

function cleanFilter(f: ListFilter): Query {
  return { from: f.from || undefined, to: f.to || undefined, supplier_id: f.supplier_id || undefined, status: f.status || undefined, q: f.q?.trim() || undefined, unpaid: f.unpaid ? '1' : undefined }
}

export const usePurchaseList = (businessId: string, kind: PurchaseKind, filter: ListFilter = {}, enabled = true) => {
  const q = cleanFilter(filter)
  return useQuery({
    queryKey: purKeys.list(businessId, kind, q),
    queryFn: ({ signal }) => api.get<DocRow[]>(biz(businessId, `/${kind}`), q, signal),
    placeholderData: (prev) => prev,
    enabled,
  })
}

export const usePurchaseDoc = <T,>(businessId: string, kind: PurchaseKind, docId: string | null | undefined) =>
  useQuery({
    queryKey: purKeys.doc(businessId, kind, docId ?? ''),
    queryFn: ({ signal }) => api.get<T>(biz(businessId, `/${kind}/${docId ?? ''}`), undefined, signal),
    enabled: Boolean(docId),
  })

export const useWithholdings = (businessId: string, from: string, to: string, objectCode = '') =>
  useQuery({
    queryKey: purKeys.withholdings(businessId, { from, to, object_code: objectCode || undefined }),
    queryFn: ({ signal }) => api.get<WithholdingRow[]>(biz(businessId, '/purchase-withholdings'), { from, to, object_code: objectCode || undefined }, signal),
  })

/** A row of GET /pph/withholdings: PPh withheld on purchase bills and expenses. */
export interface PphWithheldRow {
  id: string
  source_type: 'purchase_bill' | 'expense' | string
  source_id: string
  document_number: string
  reference: string
  date: string
  contact_id: string | null
  contact_name: string
  contact_tin: string
  contact_idtku: string
  kind: string
  object_code: string
  object_name: string
  rate: string
  base: string
  amount: string
  slip_number: string
  slip_date: string | null
  path: string
}

/** Purchase-only rows (GET /purchase-withholdings) in the shape of GET /pph/withholdings. */
export function fromPurchaseWithholding(w: WithholdingRow): PphWithheldRow {
  return {
    id: w.id,
    source_type: 'purchase_bill',
    source_id: w.bill_id ?? '',
    document_number: w.bill_number,
    reference: '',
    date: w.date,
    contact_id: w.supplier_id,
    contact_name: w.supplier_name,
    contact_tin: w.supplier_npwp,
    contact_idtku: '',
    kind: w.kind ?? '',
    object_code: w.object_code ?? '',
    object_name: w.object_name ?? '',
    rate: w.rate ?? '0',
    base: w.base ?? '0',
    amount: w.amount ?? '0',
    slip_number: w.slip_number,
    slip_date: w.slip_date,
    path: '',
  }
}

/**
 * PPh withheld in a period. With tax access this reads GET /pph/withholdings
 * (bills and expenses together); otherwise the purchases-only list.
 */
export function usePphWithheld(businessId: string, from: string, to: string, combined: boolean) {
  return useQuery({
    queryKey: [...purKeys.withholdings(businessId, { from, to }), combined ? 'all' : 'purchases'] as const,
    queryFn: async ({ signal }) =>
      combined
        ? api.get<PphWithheldRow[]>(biz(businessId, '/pph/withholdings'), { from, to }, signal)
        : (await api.get<WithholdingRow[]>(biz(businessId, '/purchase-withholdings'), { from, to }, signal)).map(fromPurchaseWithholding),
  })
}

// ---- status helpers ----

/** The bill list tabs. "unpaid" = open or partial; "overdue" = unpaid past its due date. */
export type BillTab = 'all' | 'unpaid' | 'overdue' | 'paid' | 'void'
export const BILL_TABS: BillTab[] = ['all', 'unpaid', 'overdue', 'paid', 'void']

export const isUnpaid = (status: string) => status === 'open' || status === 'partial'

export function isOverdue(row: Pick<DocRow, 'status' | 'due_date'>, today: string): boolean {
  return isUnpaid(row.status) && Boolean(row.due_date) && (row.due_date ?? '').slice(0, 10) < today
}

export function matchesBillTab(row: Pick<DocRow, 'status' | 'due_date'>, tab: BillTab, today: string): boolean {
  switch (tab) {
    case 'all':
      return true
    case 'unpaid':
      return isUnpaid(row.status)
    case 'overdue':
      return isOverdue(row, today)
    case 'paid':
      return row.status === 'paid'
    case 'void':
      return row.status === 'void'
  }
}

/** Badge tone and i18n suffix (purchases.status.<key>) for any purchase document status. */
export function statusView(status: string, opts: { overdue?: boolean } = {}): { key: string; tone: BadgeTone } {
  if (opts.overdue) return { key: 'overdue', tone: 'negative' }
  switch (status) {
    case 'open':
      return { key: 'open', tone: 'warning' }
    case 'partial':
      return { key: 'partial', tone: 'warning' }
    case 'paid':
    case 'applied':
    case 'received':
    case 'billed':
      return { key: status, tone: 'positive' }
    case 'posted':
      return { key: 'posted', tone: 'ink' }
    case 'scheduled':
      return { key: 'scheduled', tone: 'ink' }
    case 'closed':
      return { key: 'closed', tone: 'neutral' }
    case 'void':
    case 'cancelled':
      return { key: status, tone: 'faint' }
    default:
      return { key: 'other', tone: 'neutral' }
  }
}

export const KNOWN_STATUSES = ['open', 'partial', 'paid', 'applied', 'received', 'billed', 'posted', 'scheduled', 'closed', 'void', 'cancelled', 'overdue', 'other'] as const

// ---- money helpers ----

const c = (v: string | null | undefined) => toCents(v ?? '0') ?? 0n

/** Sum of decimal strings. */
export function sumMoney(values: Array<string | null | undefined>): string {
  return fromCents(values.reduce<bigint>((s, v) => s + c(v), 0n))
}

/** Stat strip of the bill list: what is unpaid, what falls due within 7 days (overdue included) and what is overdue. */
export function billStats(rows: Array<Pick<DocRow, 'status' | 'due_date' | 'balance' | 'total'>>, today: string): { unpaid: string; dueWeek: string; overdue: string } {
  const week = addDays(today, 7)
  let unpaid = 0n
  let dueWeek = 0n
  let overdue = 0n
  for (const r of rows) {
    if (!isUnpaid(r.status)) continue
    const bal = c(r.balance ?? r.total)
    unpaid += bal
    const due = (r.due_date ?? '').slice(0, 10)
    if (due && due <= week) dueWeek += bal
    if (due && due < today) overdue += bal
  }
  return { unpaid: fromCents(unpaid), dueWeek: fromCents(dueWeek), overdue: fromCents(overdue) }
}

/** YYYY-MM-DD plus n days (calendar dates, no timezone drift). */
export function addDays(date: string, n: number): string {
  const [y = 1970, m = 1, d = 1] = date.split('-').map(Number)
  const x = new Date(Date.UTC(y, m - 1, d + n))
  return x.toISOString().slice(0, 10)
}

export interface OpenBill {
  bill_id: string
  number: string
  due_date?: string | null
  balance: string
}

/**
 * Spreads a payment amount over open bills, oldest due date first, never more
 * than each bill's balance. Returns the allocations (only bills that get
 * something) and what is left over (becomes a supplier down payment).
 */
export function autoAllocate(amount: string, bills: OpenBill[]): { allocations: Allocation[]; leftover: string } {
  let left = c(amount)
  const sorted = [...bills].sort((a, b) => (a.due_date ?? '9999').localeCompare(b.due_date ?? '9999') || a.number.localeCompare(b.number))
  const allocations: Allocation[] = []
  for (const b of sorted) {
    if (left <= 0n) break
    const bal = c(b.balance)
    if (bal <= 0n) continue
    const take = bal < left ? bal : left
    allocations.push({ bill_id: b.bill_id, bill_number: b.number, amount: fromCents(take), discount: '0' })
    left -= take
  }
  return { allocations, leftover: fromCents(left < 0n ? 0n : left) }
}

/** Allocated total, discounts and what the payment leaves unallocated (negative = over-allocated). */
export function allocationSummary(amount: string, allocations: Array<Pick<Allocation, 'amount' | 'discount'>>): { allocated: string; discount: string; unallocated: string } {
  const allocated = allocations.reduce((s, a) => s + c(a.amount), 0n)
  const discount = allocations.reduce((s, a) => s + c(a.discount), 0n)
  return { allocated: fromCents(allocated), discount: fromCents(discount), unallocated: fromCents(c(amount) - allocated) }
}

/** PPh on base at rate percent, rounded down to a whole rupiah as the server does. */
export function pphAmount(base: string, rate: string): string {
  const m = /^(\d+)(?:\.(\d+))?$/.exec(rate.trim())
  const b = c(base)
  if (!m || b <= 0n) return '0'
  const frac = m[2] ?? ''
  const scaled = BigInt((m[1] ?? '0') + frac)
  // cents × percent → whole rupiah
  return String((b * scaled) / (10_000n * 10n ** BigInt(frac.length)))
}

/** Qty still open on an order line: ordered − received (for receipts) or ordered − billed (for bills). Never negative. */
export function remainingQty(ordered: string, done: string | null | undefined): string {
  const scale = (v: string) => {
    const m = /^(-)?(\d+)(?:\.(\d+))?$/.exec(v.trim())
    if (!m) return 0n
    const n = BigInt(m[2] ?? '0') * 10000n + BigInt(((m[3] ?? '') + '0000').slice(0, 4))
    return m[1] ? -n : n
  }
  const r = scale(ordered) - scale(done ?? '0')
  if (r <= 0n) return '0'
  const frac = (r % 10000n).toString().padStart(4, '0').replace(/0+$/, '')
  return `${r / 10000n}${frac ? '.' + frac : ''}`
}

/** What of a receipt line is still to bill, in the line's unit (the API's qty_unbilled when present). */
export function receiptUnbilled(l: Pick<ReceiptLine, 'qty' | 'qty_billed' | 'qty_unbilled'>): string {
  return l.qty_unbilled != null ? remainingQty(l.qty_unbilled, '0') : remainingQty(l.qty, l.qty_billed)
}

/** True when a receipt line is in another unit than the item's base unit. */
export function differentUnit(l: Pick<ReceiptLine, 'qty' | 'base_qty'>): boolean {
  return l.base_qty != null && remainingQty(l.base_qty, '0') !== remainingQty(l.qty, '0')
}

/** A blank money string from the API ("0", "0.00") reads as empty in forms. */
export const blankZero = (v: string | null | undefined) => (c(v) === 0n ? '' : (v ?? ''))

/** An API decimal ("12.5") in units of 0.0001. */
function units(v: string | null | undefined): bigint {
  const m = /^(-)?(\d+)(?:\.(\d+))?$/.exec((v ?? '').trim())
  if (!m) return 0n
  const n = BigInt(m[2] ?? '0') * 10000n + BigInt(((m[3] ?? '') + '0000').slice(0, 4))
  return m[1] ? -n : n
}

const isSet = (v: string | null | undefined) => units(v) !== 0n

/** Rounds a / b to the nearest whole number, halves up. Both positive. */
const div = (a: bigint, b: bigint) => (b === 0n ? 0n : (2n * a + b) / (2n * b))

/** A line discount for part of the line: a percent stays, an amount goes by quantity. */
export function partOfDiscount(d: Discount | null | undefined, part: string, whole: string): Discount {
  if (!d || isSet(d.percent) || !isSet(d.amount)) return d ?? noDiscount()
  return { percent: '0', amount: fromCents(div((toCents(d.amount) ?? 0n) * units(part), units(whole))) }
}

/** How much of an order line goes on the bill, in one unit. */
export interface OrderPart {
  line: Pick<OrderLine, 'qty' | 'unit_price' | 'discount'>
  part: string
  whole: string
}

/**
 * The order's discount for a bill of some of its lines: a percent stays, an
 * amount is shared by the value of what is billed now. Several bills for one
 * order together get the whole amount.
 */
export function orderDiscountFor(d: Discount | null | undefined, lines: OrderPart['line'][], parts: OrderPart[]): Discount {
  if (!d || isSet(d.percent) || !isSet(d.amount)) return d ?? noDiscount()
  // Value after the line discount, in units of 0.00000001.
  const net = (l: OrderPart['line']) => {
    const gross = units(l.qty) * units(l.unit_price)
    const pct = units(l.discount?.percent)
    return pct !== 0n ? gross - (gross * pct) / 1000000n : gross - units(l.discount?.amount) * 10000n
  }
  const all = lines.reduce((n, l) => n + net(l), 0n)
  const now = parts.reduce((n, p) => (units(p.whole) > 0n ? n + (net(p.line) * units(p.part)) / units(p.whole) : n), 0n)
  if (all <= 0n || now <= 0n) return noDiscount()
  return { percent: '0', amount: fromCents(div((toCents(d.amount) ?? 0n) * (now < all ? now : all), all)) }
}
