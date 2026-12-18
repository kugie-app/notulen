import { describe, expect, it } from 'vitest'
import { cleanQuery, downloadName, filenameFromDisposition, formatCell, indentPx, reportToCsv, rowClass, safeFileName, type Report, type ReportColumn } from './report'
import { buildQuery, findReport, fiscalYearStart, withDefaults, adaptFiscalCorrection } from './reportRegistry'
import type { TFunction } from '@notulen/i18n'

const money: ReportColumn = { key: 'a', label: 'A', type: 'money' }
const num: ReportColumn = { key: 'q', label: 'Q', type: 'number' }
const text: ReportColumn = { key: 't', label: 'T', type: 'text' }
const date: ReportColumn = { key: 'd', label: 'D', type: 'date' }

describe('formatCell', () => {
  it('formats money right-aligned with negatives in parentheses', () => {
    expect(formatCell(money, '1250000.00', 'id')).toEqual({ text: '1.250.000', negative: false, align: 'right' })
    expect(formatCell(money, '-1500.50', 'id')).toEqual({ text: '(1.500,50)', negative: true, align: 'right' })
  })
  it('leaves empty cells blank', () => {
    expect(formatCell(money, null, 'id').text).toBe('')
    expect(formatCell(text, '', 'id').text).toBe('')
  })
  it('formats quantities without trailing zeros', () => {
    expect(formatCell(num, '12.5000', 'id').text).toBe('12,5')
    expect(formatCell(num, '1250.00', 'en').text).toBe('1,250')
  })
  it('formats dates and keeps text', () => {
    expect(formatCell(date, '2026-03-05', 'id').text).not.toBe('2026-03-05')
    expect(formatCell(text, 'Kas', 'id')).toEqual({ text: 'Kas', negative: false, align: 'left' })
  })
})

describe('row styling', () => {
  it('styles by kind and indent', () => {
    expect(rowClass({ kind: 'total', values: [] })).toContain('font-semibold')
    expect(rowClass({ kind: 'line', values: [] })).toBe('')
    expect(rowClass({ kind: 'line', bold: true, values: [] })).toBe('font-semibold')
    expect(indentPx({ indent: 2, values: [] })).toBe(40)
    expect(indentPx({ values: [] })).toBe(0)
  })
})

describe('download names', () => {
  it('reads Content-Disposition', () => {
    expect(filenameFromDisposition('attachment; filename="Neraca_2026-12-31.xlsx"')).toBe('Neraca_2026-12-31.xlsx')
    expect(filenameFromDisposition("attachment; filename*=UTF-8''Laba%20rugi.pdf")).toBe('Laba rugi.pdf')
    expect(filenameFromDisposition(null)).toBeNull()
    expect(filenameFromDisposition('inline')).toBeNull()
  })
  it('falls back to the report file name', () => {
    expect(downloadName(null, 'Laba Rugi/2026', 'csv')).toBe('Laba_Rugi_2026.csv')
    expect(downloadName('attachment; filename="x.pdf"', 'y', 'pdf')).toBe('x.pdf')
    expect(safeFileName('???')).toBe('report')
  })
})

describe('queries', () => {
  it('drops empty values', () => {
    expect(cleanQuery({ a: '', b: undefined, c: false, d: true, e: 'x', f: 0 })).toEqual({ d: '1', e: 'x', f: 0 })
  })
  it('builds the balance sheet query with compare or monthly columns', () => {
    const bs = findReport('balance-sheet')!
    expect(buildQuery(bs, { as_of: '2026-06-30', compare: 'previous_year', compare_count: '2' }, 'en')).toEqual({ as_of: '2026-06-30', compare: 'previous_year', compare_count: '2', lang: 'en' })
    // monthly columns win over compare, and start at the fiscal year
    expect(buildQuery(bs, { as_of: '2026-06-30', compare: 'previous_year', columns: 'monthly' }, 'id', { fiscalYearStart: 4 })).toEqual({ as_of: '2026-06-30', columns: 'monthly', from: '2026-04-01', lang: 'id' })
  })
  it('passes only the filters a report declares', () => {
    const gl = findReport('general-ledger')!
    expect(buildQuery(gl, { from: '2026-01-01', to: '2026-01-31', account_id: 'a', item_id: 'i' }, 'id')).toEqual({ from: '2026-01-01', to: '2026-01-31', account_id: 'a', lang: 'id' })
  })
  it('fills period defaults', () => {
    const now = new Date(2026, 1, 10)
    expect(withDefaults(findReport('profit-loss')!, {}, now)).toEqual({ from: '2026-02-01', to: '2026-02-28' })
    expect(withDefaults(findReport('equity-changes')!, {}, now)).toEqual({ year: '2026' })
  })
  it('finds the fiscal year start', () => {
    expect(fiscalYearStart('2026-03-15', 4)).toBe('2025-04-01')
    expect(fiscalYearStart('2026-04-01', 4)).toBe('2026-04-01')
    expect(fiscalYearStart('2026-12-31', 1)).toBe('2026-01-01')
  })
})

describe('adapters and CSV', () => {
  const t = ((k: string) => k) as unknown as TFunction
  it('turns the fiscal correction JSON into a report', () => {
    const r: Report = adaptFiscalCorrection(
      {
        year: 2026,
        from: '2026-01-01',
        to: '2026-12-31',
        rows: [{ number: 'FA-1', name: 'Laptop', acquisition_date: '2026-01-10', fiscal_group: 'kelompok_1', fiscal_method: 'straight_line', cost: '12000000.00', commercial: '4000000.00', fiscal: '3000000.00', correction: '1000000.00', fiscal_book_value: '9000000.00' }],
        commercial: '4000000.00',
        fiscal: '3000000.00',
        correction: '1000000.00',
      },
      { t, locale: 'id', business: 'PT A', params: {} },
    )
    expect(r.columns).toHaveLength(8)
    expect(r.rows?.[0]?.values[0]).toBe('FA-1 Laptop')
    expect(r.totals?.[0]?.values[6]).toBe('1000000.00')
    const csv = reportToCsv(r)
    expect(csv.split('\n')[0]).toBe(r.columns.map((c) => c.label).join(','))
    expect(csv).toContain('FA-1 Laptop,2026-01-10')
  })
  it('quotes fields and indents the first column in CSV', () => {
    const r = { columns: [text, money], rows: [{ kind: 'account', indent: 1, values: ['Kas, kecil', '10.00'] }], totals: null } as unknown as Report
    expect(reportToCsv(r).split('\n')[1]).toBe('"  Kas, kecil",10.00')
  })
})
