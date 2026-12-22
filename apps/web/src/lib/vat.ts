import { useQuery } from '@tanstack/react-query'
import { api, ApiError, biz, type Query } from './api'
import { saveBlob } from './download'
import { API_URL } from './env'

// Tax outputs (PRO-1998, PRO-1997): the monthly VAT worksheet (SPT Masa PPN),
// the Coretax e-Faktur export and NSFP upload, input VAT reconciliation, and
// the PPh withholding lists with their BPPU export. API: internal/vat.

export type VatResult = 'kurang_bayar' | 'lebih_bayar' | 'nihil'
export type VatStatus = 'open' | 'reported'
export type VatDocType = 'sales_invoice' | 'sales_return' | 'purchase_bill' | 'purchase_return' | 'expense'

/** A stored VAT period (GET /vat/periods). Only months that were ever closed are stored. */
export interface VatPeriodRow {
  id: string
  period: string
  number: string
  status: VatStatus
  output_dpp: string
  output_ppn: string
  output_ppnbm: string
  input_dpp: string
  input_ppn: string
  net_ppn: string
  reported_at: string | null
  reopened_at: string | null
}

export interface CodeTotal {
  code: string
  label: string
  count: number
  dpp: string
  other_dpp: string
  ppn: string
  ppnbm: string
  payable: boolean
}

export interface VatSide {
  by_code: CodeTotal[]
  dpp: string
  ppn: string
  ppnbm: string
  return_dpp: string
  return_ppn: string
  return_ppnbm: string
  net_ppn: string
  non_creditable_ppn: string
}

export interface VatDoc {
  type: VatDocType
  id: string
  number: string
  date: string
  contact_id: string | null
  contact_name: string
  tax_id: string
  nsfp: string
  code: string
  dpp: string
  other_dpp: string
  ppn: string
  ppnbm: string
  creditable_ppn: string
  sign: number
  path: string
}

export interface VatIssue {
  document_type: VatDocType | 'business'
  document_id?: string
  number: string
  field: string
  code: string
  severity: 'error' | 'warning'
  path: string
}

export interface Worksheet {
  period: string
  from: string
  to: string
  status: VatStatus
  number?: string
  reported_at?: string
  output: VatSide
  input: VatSide
  net_ppn: string
  result: VatResult
  output_documents: VatDoc[]
  input_documents: VatDoc[]
  issues: VatIssue[]
}

export interface FakturImportRow {
  row: number
  reference: string
  nsfp: string
  result: 'updated' | 'not_found' | 'invalid_nsfp'
  invoice_id?: string
}

export interface FakturImportResult {
  updated: number
  not_found: number
  invalid: number
  rows: FakturImportRow[]
}

export interface InputRow {
  row: number
  seller_tin: string
  seller_name?: string
  nsfp: string
  date: string
  dpp: string
  ppn: string
}

export interface ReconMatch extends InputRow {
  by: 'nsfp' | 'seller_amount'
  document: VatDoc
  amount_mismatch: boolean
}

export interface Reconciliation {
  period: string
  matched: ReconMatch[]
  missing_in_books: InputRow[]
  missing_in_coretax: VatDoc[]
  totals: { coretax_ppn: string; books_ppn: string }
}

export type WithholdingSource = 'purchase_bill' | 'purchase_payment' | 'expense' | 'sales_payment'

export interface Withholding {
  id: string
  source_type: WithholdingSource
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

export const vatKeys = {
  all: (id: string) => ['biz', id, 'vat'] as const,
  periods: (id: string) => ['biz', id, 'vat', 'periods'] as const,
  worksheet: (id: string, period: string) => ['biz', id, 'vat', 'worksheet', period] as const,
  pph: (id: string) => ['biz', id, 'pph'] as const,
  withholdings: (id: string, list: 'withholdings' | 'prepaid', f: PphFilter) => ['biz', id, 'pph', list, f.month, f.kind, f.missingSlip] as const,
}

export const useVatPeriods = (businessId: string) =>
  useQuery({ queryKey: vatKeys.periods(businessId), queryFn: ({ signal }) => getJSON<VatPeriodRow[]>(biz(businessId, '/vat/periods'), undefined, signal) })

export const useWorksheet = (businessId: string, period: string, enabled = true) =>
  useQuery({
    queryKey: vatKeys.worksheet(businessId, period),
    queryFn: ({ signal }) => getJSON<Worksheet>(biz(businessId, `/vat/periods/${period}`), undefined, signal),
    enabled,
    staleTime: 30_000,
  })

export interface PphFilter {
  month: string
  kind: string
  missingSlip: boolean
}

export const useWithholdings = (businessId: string, list: 'withholdings' | 'prepaid', f: PphFilter) =>
  useQuery({
    queryKey: vatKeys.withholdings(businessId, list, f),
    queryFn: ({ signal }) =>
      getJSON<Withholding[]>(biz(businessId, `/pph/${list}`), { month: f.month, kind: f.kind || undefined, missing_slip: f.missingSlip ? '1' : undefined }, signal),
  })

// --- plain helpers (unit tested) ---

const PERIOD = /^\d{4}-(0[1-9]|1[0-2])$/

export function isPeriod(v: unknown): v is string {
  return typeof v === 'string' && PERIOD.test(v)
}

/** "2026-12" for the month of d. */
export function periodOf(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`
}

/** Moves a "YYYY-MM" period by n months. */
export function addMonths(period: string, n: number): string {
  const [y, m] = period.split('-').map(Number) as [number, number]
  return periodOf(new Date(y, m - 1 + n, 1))
}

/** The n months ending with `last`, newest first. */
export function recentPeriods(last: string, n: number): string[] {
  return Array.from({ length: n }, (_, i) => addMonths(last, -i))
}

/** First and last day of a period, as YYYY-MM-DD. */
export function periodRange(period: string): { from: string; to: string } {
  const [y, m] = period.split('-').map(Number) as [number, number]
  const last = new Date(y, m, 0).getDate()
  return { from: `${period}-01`, to: `${period}-${String(last).padStart(2, '0')}` }
}

/**
 * Rows for the periods list: the last `n` months (newest first) plus any
 * older stored period, each with its stored row when there is one.
 */
export function periodList(stored: VatPeriodRow[], current: string, n: number): Array<{ period: string; row?: VatPeriodRow }> {
  const byPeriod = new Map(stored.map((r) => [r.period, r]))
  const months = recentPeriods(current, n)
  const seen = new Set(months)
  const older = stored.map((r) => r.period).filter((p) => !seen.has(p) && p < current)
  return [...months, ...older.sort().reverse()].map((period) => ({ period, row: byPeriod.get(period) }))
}

/** kurang_bayar when net > 0, lebih_bayar when < 0, else nihil. net is a decimal string. */
export function resultOf(net: string): VatResult {
  const n = Number(net)
  if (n > 0) return 'kurang_bayar'
  if (n < 0) return 'lebih_bayar'
  return 'nihil'
}

export const resultTone: Record<VatResult, 'negative' | 'positive' | 'neutral'> = { kurang_bayar: 'negative', lebih_bayar: 'positive', nihil: 'neutral' }

/**
 * The app route for an API deep link ("/sales/invoices/<id>"), under the
 * business. API paths that differ from the app's routes are mapped here.
 */
export function appHref(businessId: string, path: string): string {
  const mapped = path === '/settings/business' ? '/settings' : path
  return `/b/${businessId}${mapped.startsWith('/') ? mapped : `/${mapped}`}`
}

export interface IssueCounts {
  errors: number
  warnings: number
}

export function countIssues(issues: VatIssue[]): IssueCounts {
  let errors = 0
  for (const i of issues) if (i.severity === 'error') errors++
  return { errors, warnings: issues.length - errors }
}

/** Errors first, then by document number and field. */
export function sortIssues(issues: VatIssue[]): VatIssue[] {
  return [...issues].sort((a, b) => (a.severity === b.severity ? 0 : a.severity === 'error' ? -1 : 1) || a.number.localeCompare(b.number) || a.field.localeCompare(b.field))
}

export interface FieldErrorGroup {
  /** Invoice or document number; '' for business-level fields (seller, npwp). */
  document: string
  errors: Array<{ field: string; code: string }>
}

const BUSINESS_PREFIXES = ['seller', 'business', 'withholder', 'invoices', 'items', 'file', 'invoice_ids', 'month', 'period']

/**
 * Groups a 422's field map from the Coretax/BPPU exports by document.
 * Keys look like "INV/2026/12/0007.buyer.tin", "BILL/1.PPH23.counterpart_tin"
 * (BPPU, kind dropped) or "seller.tin" / "business.npwp" (the business).
 */
export function groupExportErrors(fields: Record<string, string>): FieldErrorGroup[] {
  const groups = new Map<string, FieldErrorGroup>()
  for (const [key, code] of Object.entries(fields)) {
    const dot = key.indexOf('.')
    let doc = dot < 0 ? '' : key.slice(0, dot)
    let field = dot < 0 ? key : key.slice(dot + 1)
    if (BUSINESS_PREFIXES.includes(doc) || dot < 0) {
      doc = ''
      field = key
    } else {
      const parts = field.split('.')
      if (parts.length > 1 && /^PPH[0-9_]+$/.test(parts[0]!)) field = parts.slice(1).join('.')
    }
    const g = groups.get(doc) ?? { document: doc, errors: [] }
    g.errors.push({ field, code })
    groups.set(doc, g)
  }
  return [...groups.values()].sort((a, b) => (a.document === '' ? -1 : b.document === '' ? 1 : a.document.localeCompare(b.document)))
}

/**
 * The i18n key for a field path from a Coretax validation error, matching
 * its last meaningful segment: "lines.2.unit" → vat.field.unit,
 * "buyer.tin" → vat.field.buyer.tin. Returns null for unknown fields.
 */
export function fieldKey(field: string): string | null {
  const parts = field.split('.').filter((p) => !/^\d+$/.test(p))
  const known = new Set<string>(FIELD_KEYS)
  for (let i = 0; i < parts.length; i++) {
    const k = parts.slice(i).join('.')
    if (known.has(k)) return `vat.field.${k}`
  }
  return null
}

/** Field paths with a label in vat.field.* (both dictionaries). */
export const FIELD_KEYS = [
  'buyer.tin',
  'buyer.idtku',
  'buyer.name',
  'buyer.document_number',
  'buyer.document',
  'buyer.country',
  'buyer.email',
  'buyer.address',
  'seller.tin',
  'seller.idtku',
  'npwp',
  'business.npwp',
  'withholder.tin',
  'trx_code',
  'date',
  'code',
  'unit',
  'name',
  'qty',
  'price',
  'tax_base',
  'other_tax_base',
  'vat',
  'vat_rate',
  'lines',
  'add_info',
  'facility_stamp',
  'counterpart_tin',
  'counterpart_idtku',
  'object_code',
  'document_number',
  'document_date',
  'withholding_date',
  'rate',
  'tax_invoice_number',
  'supplier.tax_id_number',
  'invoices',
  'items',
  'tin',
  'idtku',
] as const

// --- file transfer ---

function getJSON<T>(path: string, query?: Query, signal?: AbortSignal): Promise<T> {
  return api.get<T>(path, query, signal)
}

function fileNameFrom(cd: string | null): string | null {
  if (!cd) return null
  const star = /filename\*=UTF-8''([^;]+)/i.exec(cd)
  if (star?.[1]) return decodeURIComponent(star[1])
  const plain = /filename="?([^";]+)"?/i.exec(cd)
  return plain?.[1] ?? null
}

/**
 * GETs a file (Coretax XML, ZIP, BPPU XML) with the session cookie and saves
 * it. A JSON error becomes an ApiError with its field map, so a 422 from the
 * exports can be shown per document. Returns the saved file name.
 */
export async function downloadFile(path: string, query: Query, fallbackName: (contentType: string) => string): Promise<string> {
  const url = new URL(`${API_URL}/api/v1${path}`)
  for (const [k, v] of Object.entries(query)) {
    if (v !== undefined && v !== null && String(v) !== '') url.searchParams.set(k, String(v))
  }
  let res: Response
  try {
    res = await fetch(url.toString(), { credentials: 'include' })
  } catch {
    throw new ApiError(0, 'network', 'network error')
  }
  if (!res.ok) {
    let code = res.status === 401 ? 'unauthenticated' : 'internal'
    let message = res.statusText
    let fields: Record<string, string> | undefined
    try {
      const body = (await res.json()) as { error?: { code?: string; message?: string; fields?: Record<string, string> } }
      code = body.error?.code ?? code
      message = body.error?.message ?? message
      fields = body.error?.fields
    } catch {
      /* not JSON */
    }
    throw new ApiError(res.status, code, message, fields)
  }
  const name = fileNameFrom(res.headers.get('Content-Disposition')) ?? fallbackName(res.headers.get('Content-Type') ?? '')
  saveBlob(await res.blob(), name)
  return name
}
