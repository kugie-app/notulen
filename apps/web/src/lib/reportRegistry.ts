// The report registry: every report the generic viewer
// (routes/b/$businessId/reports/$reportKey.tsx) can show. To add a report,
// add an entry here; no new screen is needed. See apps/web/README.md.

import { formatDate, type Locale, type MessageKey, type TFunction } from '@notulen/i18n'
import { isoDate } from '@notulen/ui'
import type { Query } from './api'
import { cleanQuery, type Report, type ReportRow } from './report'
import type { Module } from './types'

/** How the period is chosen. range: from–to; asOf: one date; year: a calendar or fiscal year; none: current state. */
export type PeriodKind = 'range' | 'asOf' | 'year' | 'none'

/** Extra filters the viewer can show. */
export type ReportFilter = 'account' | 'item' | 'warehouse'

/** What the viewer keeps in the URL (?from=&to=&compare=...). All strings. */
export interface ReportParams {
  from?: string
  to?: string
  as_of?: string
  year?: string
  compare?: '' | 'previous_period' | 'previous_year'
  compare_count?: string
  columns?: '' | 'monthly'
  show_zero?: '' | '1'
  account_id?: string
  item_id?: string
  warehouse_id?: string
}

export interface AdaptContext {
  t: TFunction
  locale: Locale
  business: string
  params: ReportParams
}

export interface ReportEntry {
  /** URL segment: /reports/<key> */
  key: string
  group: ReportGroup
  label: MessageKey
  description: MessageKey
  /** The member needs view on this module to see the report. */
  module: Module
  /** API path under the business, e.g. '/reports/balance-sheet' */
  endpoint: string
  period: PeriodKind
  /** Compare with previous periods/years (?compare=&compare_count=). */
  compare?: boolean
  /** One column per month (?columns=monthly). */
  monthly?: boolean
  /** Show accounts without balances (?show_zero=1). */
  showZero?: boolean
  filters?: ReportFilter[]
  /** A filter that must be set before the report loads. */
  requires?: ReportFilter
  /**
   * For endpoints that answer their own JSON rather than a Report: turns it
   * into one for the screen. Downloads still come from the endpoint with
   * ?format=xlsx|csv|pdf, so the endpoint must support it.
   */
  adapt?: (json: unknown, ctx: AdaptContext) => Report
  /** Extra query parameters derived from the params (e.g. a start date for monthly columns). */
  extraQuery?: (p: ReportParams, ctx: { fiscalYearStart: number }) => Query
  /** For endpoints with an id in the path (e.g. one bank account's statement): the path from the params. */
  endpointFor?: (p: ReportParams) => string
}

/** The API path of an entry for the given params. */
export function reportEndpoint(entry: ReportEntry, p: ReportParams): string {
  return entry.endpointFor ? entry.endpointFor(p) : entry.endpoint
}

export type ReportGroup = 'finance' | 'assets' | 'inventory' | 'sales' | 'purchases' | 'bank' | 'tax'

export const REPORT_GROUPS: Array<{ key: ReportGroup; label: MessageKey }> = [
  { key: 'finance', label: 'reports.group.finance' },
  { key: 'sales', label: 'reports.group.sales' },
  { key: 'purchases', label: 'reports.group.purchases' },
  { key: 'bank', label: 'reports.group.bank' },
  { key: 'tax', label: 'reports.group.tax' },
  { key: 'assets', label: 'reports.group.assets' },
  { key: 'inventory', label: 'reports.group.inventory' },
]

const pad = (n: number) => String(n).padStart(2, '0')

/** First day of the fiscal year containing date (fiscalYearStart is a month 1–12). */
export function fiscalYearStart(date: string, startMonth: number): string {
  const [y = 1970, m = 1] = date.split('-').map(Number)
  const year = m >= startMonth ? y : y - 1
  return `${year}-${pad(startMonth)}-01`
}

/** The params with defaults filled in for the entry's period kind. */
export function withDefaults(entry: ReportEntry, p: ReportParams, today = new Date()): ReportParams {
  const out: ReportParams = { ...p }
  if (entry.period === 'range') {
    out.from ??= isoDate(new Date(today.getFullYear(), today.getMonth(), 1))
    out.to ??= isoDate(new Date(today.getFullYear(), today.getMonth() + 1, 0))
  }
  if (entry.period === 'asOf') out.as_of ??= isoDate(today)
  if (entry.period === 'year') out.year ??= String(today.getFullYear())
  return out
}

/** The API query for an entry: period, options, filters and the language. */
export function buildQuery(entry: ReportEntry, p: ReportParams, locale: Locale, ctx: { fiscalYearStart: number } = { fiscalYearStart: 1 }): Query {
  const period =
    entry.period === 'range' ? { from: p.from, to: p.to } : entry.period === 'asOf' ? { as_of: p.as_of } : entry.period === 'year' ? { year: p.year } : {}
  const compare = entry.compare && p.compare && p.columns !== 'monthly' ? { compare: p.compare, compare_count: p.compare_count && p.compare_count !== '1' ? p.compare_count : undefined } : {}
  const monthly = entry.monthly && p.columns === 'monthly' ? { columns: 'monthly' } : {}
  const filters: Record<string, string | undefined> = {}
  for (const f of entry.filters ?? []) {
    const key = `${f}_id` as const
    filters[key] = p[key]
  }
  return cleanQuery({
    ...period,
    ...compare,
    ...monthly,
    show_zero: entry.showZero && p.show_zero === '1' ? '1' : undefined,
    ...filters,
    ...(entry.extraQuery?.(p, ctx) ?? {}),
    lang: locale,
  })
}

// ---- adapters for endpoints that answer their own JSON ----

interface RegisterJson {
  as_of: string
  categories: Array<{
    name: string
    assets: Array<{ number: string; name: string; location: string; status: string; acquisition_date: string; method: string; useful_life_months: number; cost: string; accumulated: string; book_value: string }> | null
    cost: string
    accumulated: string
    book_value: string
  }> | null
  cost: string
  accumulated: string
  book_value: string
}

const methodKey = (m: string): MessageKey => (m === 'declining_balance' ? 'reports.method.declining_balance' : m === 'none' ? 'reports.method.none' : 'reports.method.straight_line')

export function adaptAssetRegister(json: unknown, { t, locale, business }: AdaptContext): Report {
  const r = json as RegisterJson
  const rows: ReportRow[] = []
  for (const c of r.categories ?? []) {
    rows.push({ kind: 'group', bold: true, values: [c.name || t('reports.assets.noCategory'), null, null, null, null, null, null, null] })
    for (const a of c.assets ?? []) {
      rows.push({ kind: 'line', indent: 1, values: [`${a.number} ${a.name}`, a.acquisition_date, a.location, t(methodKey(a.method)), String(a.useful_life_months), a.cost, a.accumulated, a.book_value] })
    }
    rows.push({ kind: 'subtotal', bold: true, values: [t('reports.subtotal'), null, null, null, null, c.cost, c.accumulated, c.book_value] })
  }
  return {
    kind: 'asset_register',
    title: t('reports.assetRegister'),
    business,
    period: t('reports.period.asOf', { date: formatDate(r.as_of, locale, 'long') }),
    subtitle: '',
    lang: locale,
    columns: [
      { key: 'asset', label: t('reports.col.asset'), type: 'text' },
      { key: 'acquired', label: t('reports.col.acquired'), type: 'date' },
      { key: 'location', label: t('reports.col.location'), type: 'text' },
      { key: 'method', label: t('reports.col.method'), type: 'text' },
      { key: 'life', label: t('reports.col.lifeMonths'), type: 'number' },
      { key: 'cost', label: t('reports.col.cost'), type: 'money' },
      { key: 'accumulated', label: t('reports.col.accumulated'), type: 'money' },
      { key: 'book_value', label: t('reports.col.bookValue'), type: 'money' },
    ],
    rows,
    totals: [{ kind: 'total', bold: true, values: [t('reports.total'), null, null, null, null, r.cost, r.accumulated, r.book_value] }],
    file_name: `${t('reports.assetRegister')}_${r.as_of}`,
    generated_at: new Date().toISOString(),
  }
}

interface FiscalJson {
  year: number
  from: string
  to: string
  rows: Array<{ number: string; name: string; acquisition_date: string; fiscal_group: string; fiscal_method: string; cost: string; commercial: string; fiscal: string; correction: string; fiscal_book_value: string }> | null
  commercial: string
  fiscal: string
  correction: string
}

export function adaptFiscalCorrection(json: unknown, { t, locale, business }: AdaptContext): Report {
  const r = json as FiscalJson
  return {
    kind: 'fiscal_correction',
    title: t('reports.fiscalCorrection'),
    business,
    period: t('reports.period.range', { from: formatDate(r.from, locale, 'long'), to: formatDate(r.to, locale, 'long') }),
    subtitle: '',
    lang: locale,
    columns: [
      { key: 'asset', label: t('reports.col.asset'), type: 'text' },
      { key: 'acquired', label: t('reports.col.acquired'), type: 'date' },
      { key: 'group', label: t('reports.col.fiscalGroup'), type: 'text' },
      { key: 'cost', label: t('reports.col.cost'), type: 'money' },
      { key: 'commercial', label: t('reports.col.commercial'), type: 'money' },
      { key: 'fiscal', label: t('reports.col.fiscal'), type: 'money' },
      { key: 'correction', label: t('reports.col.correction'), type: 'money' },
      { key: 'fiscal_book', label: t('reports.col.fiscalBookValue'), type: 'money' },
    ],
    rows: (r.rows ?? []).map((a) => ({
      kind: 'line',
      values: [`${a.number} ${a.name}`, a.acquisition_date, `${a.fiscal_group} · ${t(methodKey(a.fiscal_method))}`, a.cost, a.commercial, a.fiscal, a.correction, a.fiscal_book_value],
    })),
    totals: [{ kind: 'total', bold: true, values: [t('reports.total'), null, null, null, r.commercial, r.fiscal, r.correction, null] }],
    footer: t('reports.fiscalCorrection.note'),
    file_name: `${t('reports.fiscalCorrection')}_${r.year}`,
    generated_at: new Date().toISOString(),
  }
}

interface StockJson {
  rows: Array<{ item_code: string; item_name: string; warehouse_name: string; qty: string; avg_cost: string; value: string; min_stock: string }> | null
  total_value: string
}

export function adaptStock(json: unknown, { t, locale, business }: AdaptContext): Report {
  const r = json as StockJson
  const today = isoDate(new Date())
  return {
    kind: 'stock_on_hand',
    title: t('reports.stock'),
    business,
    period: t('reports.period.asOf', { date: formatDate(today, locale, 'long') }),
    subtitle: '',
    lang: locale,
    columns: [
      { key: 'code', label: t('reports.col.code'), type: 'text' },
      { key: 'item', label: t('reports.col.item'), type: 'text' },
      { key: 'warehouse', label: t('reports.col.warehouse'), type: 'text' },
      { key: 'qty', label: t('reports.col.qty'), type: 'number' },
      { key: 'avg_cost', label: t('reports.col.avgCost'), type: 'money' },
      { key: 'value', label: t('reports.col.value'), type: 'money' },
    ],
    rows: (r.rows ?? []).map((s) => ({ kind: 'line', values: [s.item_code, s.item_name, s.warehouse_name, s.qty, s.avg_cost, s.value] })),
    totals: [{ kind: 'total', bold: true, values: [t('reports.total'), null, null, null, null, r.total_value] }],
    file_name: `${t('reports.stock')}_${today}`,
    generated_at: new Date().toISOString(),
  }
}

interface StockCardJson {
  opening_qty: string
  opening_value: string
  closing_qty: string
  closing_value: string
  lines: Array<{ date: string; source_type: string; source_number: string; qty_in: string; qty_out: string; unit_cost: string; value: string; balance_qty: string; balance_value: string }> | null
}

const zeroish = (v: string) => /^-?0*(\.0*)?$/.test(v)

export function adaptStockCard(json: unknown, { t, locale, business, params }: AdaptContext): Report {
  const r = json as StockCardJson
  const rows: ReportRow[] = [{ kind: 'line', bold: true, values: [params.from ?? null, null, t('reports.opening'), null, null, null, null, r.opening_qty, r.opening_value] }]
  for (const l of r.lines ?? []) {
    rows.push({
      kind: 'line',
      values: [l.date, l.source_number, sourceLabel(l.source_type, t), zeroish(l.qty_in) ? null : l.qty_in, zeroish(l.qty_out) ? null : l.qty_out, l.unit_cost, l.value, l.balance_qty, l.balance_value],
    })
  }
  return {
    kind: 'stock_card',
    title: t('reports.stockCard'),
    business,
    period: t('reports.period.range', { from: formatDate(params.from ?? null, locale, 'long'), to: formatDate(params.to ?? null, locale, 'long') }),
    subtitle: '',
    lang: locale,
    columns: [
      { key: 'date', label: t('reports.col.date'), type: 'date' },
      { key: 'number', label: t('reports.col.number'), type: 'text' },
      { key: 'source', label: t('reports.col.source'), type: 'text' },
      { key: 'in', label: t('reports.col.qtyIn'), type: 'number' },
      { key: 'out', label: t('reports.col.qtyOut'), type: 'number' },
      { key: 'unit_cost', label: t('reports.col.unitCost'), type: 'money' },
      { key: 'value', label: t('reports.col.value'), type: 'money' },
      { key: 'balance_qty', label: t('reports.col.balanceQty'), type: 'number' },
      { key: 'balance_value', label: t('reports.col.balanceValue'), type: 'money' },
    ],
    rows,
    totals: [{ kind: 'total', bold: true, values: [params.to ?? null, null, t('reports.closing'), null, null, null, null, r.closing_qty, r.closing_value] }],
    file_name: `${t('reports.stockCard')}_${params.from ?? ''}_${params.to ?? ''}`,
    generated_at: new Date().toISOString(),
  }
}

const sourceKeys: Record<string, MessageKey> = {
  stock_adjustment: 'reports.source.stock_adjustment',
  stock_transfer: 'reports.source.stock_transfer',
  stock_count: 'reports.source.stock_count',
  sales_invoice: 'reports.source.sales_invoice',
  purchase_bill: 'reports.source.purchase_bill',
}

function sourceLabel(s: string, t: TFunction): string {
  const k = sourceKeys[s]
  return k ? t(k) : s
}

// ---- the registry ----

export const REPORTS: ReportEntry[] = [
  {
    key: 'balance-sheet',
    group: 'finance',
    label: 'reports.balanceSheet',
    description: 'reports.balanceSheet.desc',
    module: 'reports',
    endpoint: '/reports/balance-sheet',
    period: 'asOf',
    compare: true,
    monthly: true,
    showZero: true,
    // Monthly columns run from the start of the fiscal year to the as-of date.
    extraQuery: (p, ctx) => (p.columns === 'monthly' && p.as_of ? { from: fiscalYearStart(p.as_of, ctx.fiscalYearStart) } : {}),
  },
  { key: 'profit-loss', group: 'finance', label: 'reports.profitLoss', description: 'reports.profitLoss.desc', module: 'reports', endpoint: '/reports/profit-loss', period: 'range', compare: true, monthly: true, showZero: true },
  { key: 'cash-flow', group: 'finance', label: 'reports.cashFlow', description: 'reports.cashFlow.desc', module: 'reports', endpoint: '/reports/cash-flow', period: 'range' },
  { key: 'cash-summary', group: 'finance', label: 'reports.cashSummary', description: 'reports.cashSummary.desc', module: 'reports', endpoint: '/reports/cash-summary', period: 'range' },
  { key: 'trial-balance', group: 'finance', label: 'reports.trialBalance', description: 'reports.trialBalance.desc', module: 'reports', endpoint: '/reports/trial-balance', period: 'range', showZero: true },
  { key: 'general-ledger', group: 'finance', label: 'reports.generalLedger', description: 'reports.generalLedger.desc', module: 'reports', endpoint: '/reports/general-ledger', period: 'range', filters: ['account'] },
  { key: 'journal', group: 'finance', label: 'reports.journal', description: 'reports.journal.desc', module: 'reports', endpoint: '/reports/journal', period: 'range' },
  { key: 'equity-changes', group: 'finance', label: 'reports.equityChanges', description: 'reports.equityChanges.desc', module: 'reports', endpoint: '/reports/equity-changes', period: 'year' },
  { key: 'asset-register', group: 'assets', label: 'reports.assetRegister', description: 'reports.assetRegister.desc', module: 'assets', endpoint: '/assets/reports/register', period: 'asOf', adapt: adaptAssetRegister },
  { key: 'fiscal-correction', group: 'assets', label: 'reports.fiscalCorrection', description: 'reports.fiscalCorrection.desc', module: 'assets', endpoint: '/assets/reports/fiscal', period: 'year', adapt: adaptFiscalCorrection },
  { key: 'stock', group: 'inventory', label: 'reports.stock', description: 'reports.stock.desc', module: 'inventory', endpoint: '/inventory/stock', period: 'none', filters: ['warehouse'], adapt: adaptStock },
  {
    key: 'stock-card',
    group: 'inventory',
    label: 'reports.stockCard',
    description: 'reports.stockCard.desc',
    module: 'inventory',
    endpoint: '/inventory/stock-card',
    period: 'range',
    filters: ['item', 'warehouse'],
    requires: 'item',
    adapt: adaptStockCard,
  },
  { key: 'pph-summary', group: 'tax', label: 'reports.pphSummary', description: 'reports.pphSummary.desc', module: 'tax', endpoint: '/pph/summary', period: 'range' },
  // Sales, purchases and bank reports: add entries here with group 'sales' | 'purchases' | 'bank'
  // once their endpoints answer an export.Report (see apps/web/README.md).
  { key: 'ap-ageing', group: 'purchases', label: 'reports.apAgeing', description: 'reports.apAgeing.desc', module: 'purchases', endpoint: '/purchase-reports/ap-ageing', period: 'asOf' },
  {
    key: 'ap-ageing-detail',
    group: 'purchases',
    label: 'reports.apAgeingDetail',
    description: 'reports.apAgeingDetail.desc',
    module: 'purchases',
    endpoint: '/purchase-reports/ap-ageing',
    period: 'asOf',
    extraQuery: () => ({ detail: '1' }),
  },
  { key: 'purchases-by-supplier', group: 'purchases', label: 'reports.purchasesBySupplier', description: 'reports.purchasesBySupplier.desc', module: 'purchases', endpoint: '/purchase-reports/purchases-by-supplier', period: 'range' },
  { key: 'purchases-by-item', group: 'purchases', label: 'reports.purchasesByItem', description: 'reports.purchasesByItem.desc', module: 'purchases', endpoint: '/purchase-reports/purchases-by-item', period: 'range' },
  { key: 'outstanding-purchase-orders', group: 'purchases', label: 'reports.outstandingOrders', description: 'reports.outstandingOrders.desc', module: 'purchases', endpoint: '/purchase-reports/outstanding-orders', period: 'none' },
  { key: 'grni', group: 'purchases', label: 'reports.grni', description: 'reports.grni.desc', module: 'purchases', endpoint: '/purchase-reports/grni', period: 'asOf' },
  { key: 'pph-withheld', group: 'purchases', label: 'reports.pphWithheld', description: 'reports.pphWithheld.desc', module: 'purchases', endpoint: '/purchase-reports/pph-withheld', period: 'range' },
  {
    key: 'expenses-by-account',
    group: 'purchases',
    label: 'reports.expensesByAccount',
    description: 'reports.expensesByAccount.desc',
    module: 'expenses',
    endpoint: '/expenses/report',
    period: 'range',
    extraQuery: () => ({ group_by: 'account' }),
  },
  {
    key: 'expenses-by-payee',
    group: 'purchases',
    label: 'reports.expensesByPayee',
    description: 'reports.expensesByPayee.desc',
    module: 'expenses',
    endpoint: '/expenses/report',
    period: 'range',
    extraQuery: () => ({ group_by: 'payee' }),
  },
  {
    key: 'bank-statement',
    group: 'bank',
    label: 'reports.bankStatement',
    description: 'reports.bankStatement.desc',
    module: 'bank',
    endpoint: '/bank-accounts',
    endpointFor: (p) => `/bank-accounts/${p.account_id ?? ''}/statement-report`,
    period: 'range',
    filters: ['account'],
    requires: 'account',
  },
  { key: 'ar-ageing', group: 'sales', label: 'reports.arAgeing', description: 'reports.arAgeing.desc', module: 'sales', endpoint: '/sales/reports/ar-ageing', period: 'asOf' },
  { key: 'ar-ageing-detail', group: 'sales', label: 'reports.arAgeingDetail', description: 'reports.arAgeingDetail.desc', module: 'sales', endpoint: '/sales/reports/ar-ageing-detail', period: 'asOf' },
  { key: 'sales-by-customer', group: 'sales', label: 'reports.salesByCustomer', description: 'reports.salesByCustomer.desc', module: 'sales', endpoint: '/sales/reports/by-customer', period: 'range' },
  { key: 'sales-by-item', group: 'sales', label: 'reports.salesByItem', description: 'reports.salesByItem.desc', module: 'sales', endpoint: '/sales/reports/by-item', period: 'range' },
  { key: 'sales-invoices', group: 'sales', label: 'reports.salesInvoices', description: 'reports.salesInvoices.desc', module: 'sales', endpoint: '/sales/reports/invoices', period: 'range' },
  { key: 'sales-payments', group: 'sales', label: 'reports.salesPayments', description: 'reports.salesPayments.desc', module: 'sales', endpoint: '/sales/reports/payments', period: 'range' },
]

export function findReport(key: string): ReportEntry | undefined {
  return REPORTS.find((r) => r.key === key)
}
