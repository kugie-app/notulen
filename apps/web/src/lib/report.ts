// The tabular report shape every downloadable report uses (the API's
// export.Report), and the pure helpers the generic report viewer needs:
// cell formatting, row styling, query building, CSV and file names.

import { formatDate, type Locale } from '@notulen/i18n'
import { formatIDR, toCents } from '@notulen/ui'
import { formatQty } from './qty'
import type { Query } from './api'

export type ColumnType = 'money' | 'number' | 'text' | 'date'

export interface ReportColumn {
  key: string
  label: string
  type: ColumnType
}

/** section | group | account | line | subtotal | total | blank */
export type RowKind = 'section' | 'group' | 'account' | 'line' | 'subtotal' | 'total' | 'blank'

export type CellValue = string | number | boolean | null

export interface ReportRow {
  kind?: RowKind
  indent?: number
  bold?: boolean
  account_id?: string
  /** One per column. Money and numbers are decimal strings, dates YYYY-MM-DD. */
  values: CellValue[]
}

export interface Report {
  kind: string
  title: string
  business: string
  period: string
  subtitle: string
  lang: string
  columns: ReportColumn[]
  rows: ReportRow[] | null
  totals: ReportRow[] | null
  footer?: string
  /** Download name without extension, e.g. "Neraca_2026-12-31" */
  file_name: string
  generated_at: string
  meta?: Record<string, unknown>
}

export interface FormattedCell {
  text: string
  negative: boolean
  align: 'left' | 'right'
}

/** Formats one cell for the screen, following the column type. Negative money shows in parentheses like the PDF. */
export function formatCell(col: ReportColumn, value: CellValue | undefined, locale: Locale): FormattedCell {
  const right = col.type === 'money' || col.type === 'number'
  const align = right ? 'right' : 'left'
  if (value === null || value === undefined || value === '') return { text: '', negative: false, align }
  if (col.type === 'money') {
    const cents = typeof value === 'boolean' ? null : toCents(String(value))
    if (cents === null) return { text: String(value), negative: false, align }
    const neg = cents < 0n
    const abs = formatIDR(String(value).replace(/^-/, ''), { symbol: false })
    return { text: neg ? `(${abs})` : abs, negative: neg, align }
  }
  if (col.type === 'number') {
    const s = String(value)
    return { text: formatQty(s, locale), negative: s.startsWith('-'), align }
  }
  if (col.type === 'date') return { text: /^\d{4}-\d{2}-\d{2}/.test(String(value)) ? formatDate(String(value).slice(0, 10), locale) : String(value), negative: false, align }
  return { text: String(value), negative: false, align }
}

/** Tailwind classes for a row, by kind and bold. */
export function rowClass(row: ReportRow): string {
  switch (row.kind) {
    case 'section':
      return 'bg-canvas/60 text-[12px] font-semibold tracking-[0.04em] text-ink-dim uppercase'
    case 'group':
      return 'font-semibold'
    case 'subtotal':
      return 'border-t border-border-strong font-semibold'
    case 'total':
      return 'border-t-2 border-ink font-semibold'
    case 'blank':
      return 'h-4'
    default:
      return row.bold ? 'font-semibold' : ''
  }
}

/** Left padding of the first cell: 20px per indent level. */
export const indentPx = (row: ReportRow) => (row.indent ?? 0) * 20

/** Drops empty values so the URL stays short; booleans become "1". */
export function cleanQuery(q: Record<string, string | number | boolean | null | undefined>): Query {
  const out: Query = {}
  for (const [k, v] of Object.entries(q)) {
    if (v === undefined || v === null || v === '' || v === false) continue
    out[k] = v === true ? '1' : v
  }
  return out
}

/** filename="Neraca_2026-12-31.xlsx" (or RFC 5987 filename*=) from a Content-Disposition header. */
export function filenameFromDisposition(header: string | null | undefined): string | null {
  if (!header) return null
  const star = /filename\*\s*=\s*(?:UTF-8'')?([^;]+)/i.exec(header)
  if (star?.[1]) {
    try {
      return decodeURIComponent(star[1].trim().replace(/^"|"$/g, ''))
    } catch {
      /* fall through */
    }
  }
  const plain = /filename\s*=\s*"?([^";]+)"?/i.exec(header)
  return plain?.[1]?.trim() || null
}

/** Mirrors the server's SafeFileName: letters, digits, - _ . ; spaces and / become _. */
export function safeFileName(s: string): string {
  const out = s.replace(/[ /]/g, '_').replace(/[^A-Za-z0-9._-]/g, '')
  return out || 'report'
}

/** The download name: the server's header when readable, else the report's file_name plus extension. */
export function downloadName(header: string | null | undefined, fileName: string | undefined, format: string): string {
  return filenameFromDisposition(header) ?? `${safeFileName(fileName ?? 'report')}.${format}`
}

function csvField(s: string): string {
  return /[",\n;]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

/** CSV of a report, values plain (no grouping), like the server's CSV. For reports built in the browser. */
export function reportToCsv(r: Report): string {
  const lines = [r.columns.map((c) => csvField(c.label)).join(',')]
  for (const row of [...(r.rows ?? []), ...(r.totals ?? [])]) {
    if (row.kind === 'blank') {
      lines.push('')
      continue
    }
    lines.push(
      r.columns
        .map((_c, i) => {
          const v = row.values[i]
          if (v === null || v === undefined) return ''
          const s = String(v)
          return csvField(i === 0 && row.indent ? '  '.repeat(row.indent) + s : s)
        })
        .join(','),
    )
  }
  return lines.join('\n') + '\n'
}
