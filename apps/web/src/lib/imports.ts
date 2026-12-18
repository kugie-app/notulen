// Data import, backup/export and portfolio: API shapes and the pure helpers
// behind Pengaturan → Impor data, Cadangan & ekspor and the portfolio page.

import { useQuery } from '@tanstack/react-query'
import { api, biz } from './api'

export type ImportEntity =
  | 'account'
  | 'contact'
  | 'item'
  | 'opening'
  | 'stock'
  | 'asset'
  | 'sales_invoice'
  | 'purchase_bill'
  | 'sales_payment'
  | 'purchase_payment'
  | 'journal'

export const IMPORT_ENTITIES: ImportEntity[] = ['account', 'contact', 'item', 'opening', 'stock', 'asset', 'purchase_bill', 'sales_invoice', 'purchase_payment', 'sales_payment', 'journal']

export type ImportStatus = 'uploaded' | 'queued' | 'running' | 'committed' | 'failed' | 'undone'

/** One spec's column map: field → header aliases. */
export interface FieldSpec {
  layout?: string
  header: Record<string, string[]>
  line?: Record<string, string[]>
  expense?: Record<string, string[]>
}

export interface ImportPreset {
  id: string
  label: string
  label_en: string
  description: string
  order: string[]
  specs: Array<FieldSpec & { id: string; entity: string; label: string }> | null
  entities: string[]
}

export interface PresetsResponse {
  presets: ImportPreset[]
  /** Generic column names per entity (the manual mapper's field list). */
  fields: Record<string, FieldSpec>
}

export interface SheetAssignment {
  file_no: number
  file: string
  sheet: string
  spec_id?: string
  /** "" = skip this sheet */
  entity: string
  layout?: string
  columns?: Record<string, string>
  matched?: Record<string, string>
  headers?: string[]
  date_order?: string
  rows: number
}

export interface ImportOptions {
  opening_date?: string
  from?: string
  to?: string
  skip_invalid?: boolean
}

export interface EntityCount {
  rows: number
  created: number
  existing: number
  skipped: number
  failed: number
}

export interface ImportSummary {
  entities?: Record<string, EntityCount> | null
  errors: number
  warnings: number
}

export interface DataImport {
  id: string
  preset: string
  status: ImportStatus
  sheets: SheetAssignment[]
  options: ImportOptions
  summary: ImportSummary
  error: string
  files: string[] | null
  created_by: string | null
  created_at: string
  committed_at: string | null
  undone_at: string | null
}

export interface ImportIssue {
  level: 'error' | 'warning' | 'info'
  file?: string
  sheet: string
  row: number
  cell: string
  code: string
  message: string
}

export interface ImportPreview {
  summary: ImportSummary
  issues: ImportIssue[] | null
  sheets: Array<SheetAssignment & { sample: Array<Record<string, string>> }> | null
}

export interface ImportLogEntry {
  level: 'error' | 'warning' | 'info'
  sheet: string
  row: number
  cell: string
  code: string
  message: string
  created_at: string
}

export interface DataExport {
  id: string
  status: 'queued' | 'running' | 'ready' | 'failed'
  size_bytes: number
  counts: Record<string, number>
  error: string
  requested_by: string | null
  created_at: string
  finished_at: string | null
  url?: string
}

export interface PortfolioRow {
  business_id: string
  name: string
  role: string
  plan: string
  cash_bank: string | null
  receivables: string | null
  payables: string | null
  overdue_invoices: number | null
  overdue_bills: number | null
  overdue_count: number
  last_vat_period_closed: string | null
  open_actions: number
  lock_date: string | null
}

// ---- queries ----

export const importKeys = {
  presets: (id: string) => ['biz', id, 'imports', 'presets'] as const,
  list: (id: string) => ['biz', id, 'imports', 'list'] as const,
  one: (id: string, importId: string) => ['biz', id, 'imports', 'one', importId] as const,
  preview: (id: string, importId: string) => ['biz', id, 'imports', 'preview', importId] as const,
  log: (id: string, importId: string) => ['biz', id, 'imports', 'log', importId] as const,
  exports: (id: string) => ['biz', id, 'exports'] as const,
  portfolio: ['me', 'portfolio'] as const,
}

export const useImportPresets = (id: string) =>
  useQuery({ queryKey: importKeys.presets(id), queryFn: ({ signal }) => api.get<PresetsResponse>(biz(id, '/imports/presets'), undefined, signal), staleTime: 10 * 60_000 })

export const useImports = (id: string, enabled = true) =>
  useQuery({
    queryKey: importKeys.list(id),
    queryFn: ({ signal }) => api.get<DataImport[]>(biz(id, '/imports'), undefined, signal),
    enabled,
    refetchInterval: (q) => ((q.state.data ?? []).some((i) => isBusy(i.status)) ? 2000 : false),
  })

/** One import; polls every 1.5 s while it is queued or running. */
export const useImport = (id: string, importId: string | undefined) =>
  useQuery({
    queryKey: importKeys.one(id, importId ?? ''),
    queryFn: ({ signal }) => api.get<DataImport>(biz(id, `/imports/${importId}`), undefined, signal),
    enabled: Boolean(importId),
    refetchInterval: (q) => (q.state.data && isBusy(q.state.data.status) ? 1500 : false),
  })

export const useImportPreview = (id: string, importId: string | undefined, enabled: boolean) =>
  useQuery({
    queryKey: importKeys.preview(id, importId ?? ''),
    queryFn: ({ signal }) => api.get<ImportPreview>(biz(id, `/imports/${importId}/preview`), undefined, signal),
    enabled: Boolean(importId) && enabled,
    staleTime: 0,
    retry: false,
  })

export const useImportLog = (id: string, importId: string | undefined, enabled: boolean) =>
  useQuery({
    queryKey: importKeys.log(id, importId ?? ''),
    queryFn: ({ signal }) => api.get<ImportLogEntry[]>(biz(id, `/imports/${importId}/log`), undefined, signal),
    enabled: Boolean(importId) && enabled,
  })

export const useExports = (id: string, enabled = true) =>
  useQuery({
    queryKey: importKeys.exports(id),
    queryFn: ({ signal }) => api.get<DataExport[]>(biz(id, '/exports'), undefined, signal),
    enabled,
    refetchInterval: (q) => ((q.state.data ?? []).some((e) => e.status === 'queued' || e.status === 'running') ? 2000 : false),
  })

export const usePortfolio = () =>
  useQuery({ queryKey: importKeys.portfolio, queryFn: ({ signal }) => api.get<{ businesses: PortfolioRow[] }>('/me/portfolio', undefined, signal).then((r) => r.businesses ?? []) })

// ---- pure helpers ----

export function isBusy(s: ImportStatus): boolean {
  return s === 'queued' || s === 'running'
}

export type WizardStep = 'source' | 'mapping' | 'preview' | 'running' | 'result'

export const WIZARD_STEPS: WizardStep[] = ['source', 'mapping', 'preview', 'running', 'result']

/** Sheets the import will read (an entity is assigned). */
export function assignedSheets(imp: Pick<DataImport, 'sheets'>): SheetAssignment[] {
  return (imp.sheets ?? []).filter((s) => s.entity !== '')
}

/**
 * The API asks for a mapping when no sheet of the upload was recognised, or
 * when the person chose the "any spreadsheet" preset (the mapper is the point).
 */
export function needsMapping(imp: Pick<DataImport, 'sheets' | 'preset'>): boolean {
  return assignedSheets(imp).length === 0 || imp.preset === 'generic'
}

/**
 * Where the wizard stands for an import. `mapped` says the person already
 * confirmed the mapping in this session (so a generic import moves on).
 */
export function wizardStep(imp: Pick<DataImport, 'sheets' | 'preset' | 'status'> | null | undefined, mapped = false): WizardStep {
  if (!imp) return 'source'
  if (isBusy(imp.status)) return 'running'
  if (imp.status === 'committed' || imp.status === 'undone') return 'result'
  if (imp.status === 'failed') return 'result'
  if (needsMapping(imp) && !(mapped && assignedSheets(imp).length > 0)) return 'mapping'
  return 'preview'
}

/** Totals over every entity of a summary. */
export function summaryTotals(s: ImportSummary | null | undefined): EntityCount {
  const out: EntityCount = { rows: 0, created: 0, existing: 0, skipped: 0, failed: 0 }
  for (const c of Object.values(s?.entities ?? {})) {
    out.rows += c.rows
    out.created += c.created
    out.existing += c.existing
    out.skipped += c.skipped
    out.failed += c.failed
  }
  return out
}

/** Summary entities in processing order (known order first, then the rest by name). */
export function orderedEntities(s: ImportSummary | null | undefined, order: string[] = IMPORT_ENTITIES): Array<[string, EntityCount]> {
  const ents = s?.entities ?? {}
  const keys = Object.keys(ents)
  const known = order.filter((e) => keys.includes(e))
  const rest = keys.filter((k) => !order.includes(k)).sort()
  return [...known, ...rest].map((k) => [k, ents[k]!] as [string, EntityCount])
}

/** Issues grouped by level, errors first; info lines last. */
export function sortIssues<T extends { level: string; sheet: string; row: number }>(issues: T[] | null | undefined): T[] {
  const rank = (l: string) => (l === 'error' ? 0 : l === 'warning' ? 1 : 2)
  return [...(issues ?? [])].sort((a, b) => rank(a.level) - rank(b.level) || a.sheet.localeCompare(b.sheet) || a.row - b.row)
}

/** "Sheet1!B7" style reference for an issue; falls back to the row. */
export function cellRef(i: { sheet: string; row: number; cell: string }): string {
  if (i.cell) return i.sheet ? `${i.sheet} · ${i.cell}` : i.cell
  if (i.row > 0) return i.sheet ? `${i.sheet} · ${i.row}` : String(i.row)
  return i.sheet
}

/** Mapping fields of an entity: header fields, then line.* and expense.* fields. */
export function mappingFields(spec: FieldSpec | undefined): string[] {
  if (!spec) return []
  const h = Object.keys(spec.header ?? {}).sort()
  const l = Object.keys(spec.line ?? {})
    .sort()
    .map((f) => `line.${f}`)
  const e = Object.keys(spec.expense ?? {})
    .sort()
    .map((f) => `expense.${f}`)
  return [...h, ...l, ...e]
}

/** Drops empty column overrides so the API falls back to auto-detection. */
export function cleanColumns(cols: Record<string, string> | undefined): Record<string, string> | undefined {
  if (!cols) return undefined
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(cols)) if (v.trim() !== '') out[k] = v.trim()
  return Object.keys(out).length ? out : undefined
}

/**
 * Parses the backdate limit input: blank = no limit (null), a whole number
 * of days 0–3650 (what PATCH /members/{id} accepts), otherwise 'invalid'.
 */
export function parseBackdateDays(input: string): number | null | 'invalid' {
  const s = input.trim()
  if (s === '') return null
  if (!/^\d+$/.test(s)) return 'invalid'
  const n = Number(s)
  return n >= 0 && n <= 3650 ? n : 'invalid'
}

/** 1536 → "1,5 KB" (id) / "1.5 KB" (en). */
export function formatBytes(n: number, locale: 'id' | 'en' = 'id'): string {
  const units = ['B', 'KB', 'MB', 'GB']
  let v = n
  let u = 0
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024
    u++
  }
  const s = u === 0 ? String(Math.round(v)) : v.toLocaleString(locale === 'id' ? 'id-ID' : 'en-US', { maximumFractionDigits: 1 })
  return `${s} ${units[u]}`
}

/** "2026-11" → localized month and year, e.g. "Nov 2026". */
export function formatPeriod(p: string | null | undefined, locale: 'id' | 'en' = 'id'): string {
  if (!p) return ''
  const m = /^(\d{4})-(\d{2})$/.exec(p)
  if (!m) return p
  const d = new Date(Number(m[1]), Number(m[2]) - 1, 1)
  return d.toLocaleDateString(locale === 'id' ? 'id-ID' : 'en-US', { month: 'short', year: 'numeric' })
}
