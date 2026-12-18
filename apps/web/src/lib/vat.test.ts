import { describe, expect, it } from 'vitest'
import { addMonths, appHref, countIssues, fieldKey, groupExportErrors, isPeriod, periodList, periodRange, recentPeriods, resultOf, sortIssues, type VatIssue, type VatPeriodRow } from './vat'

const row = (period: string, status: 'open' | 'reported' = 'reported'): VatPeriodRow => ({
  id: period,
  period,
  number: `PPN/${period}`,
  status,
  output_dpp: '0',
  output_ppn: '0',
  output_ppnbm: '0',
  input_dpp: '0',
  input_ppn: '0',
  net_ppn: '0',
  reported_at: null,
  reopened_at: null,
})

describe('periods', () => {
  it('validates and moves YYYY-MM', () => {
    expect(isPeriod('2026-12')).toBe(true)
    expect(isPeriod('2026-13')).toBe(false)
    expect(isPeriod('2026-1')).toBe(false)
    expect(addMonths('2026-12', 1)).toBe('2027-01')
    expect(addMonths('2026-01', -1)).toBe('2025-12')
    expect(recentPeriods('2026-02', 3)).toEqual(['2026-02', '2026-01', '2025-12'])
    expect(periodRange('2028-02')).toEqual({ from: '2028-02-01', to: '2028-02-29' })
  })
  it('lists recent months plus older stored periods, newest first', () => {
    const list = periodList([row('2026-11'), row('2025-03'), row('2024-12')], '2026-12', 2)
    expect(list.map((r) => r.period)).toEqual(['2026-12', '2026-11', '2025-03', '2024-12'])
    expect(list[0]!.row).toBeUndefined()
    expect(list[1]!.row?.number).toBe('PPN/2026-11')
  })
  it('maps the net to a result', () => {
    expect(resultOf('1500.00')).toBe('kurang_bayar')
    expect(resultOf('-2')).toBe('lebih_bayar')
    expect(resultOf('0.00')).toBe('nihil')
  })
})

describe('issues', () => {
  const issue = (number: string, severity: 'error' | 'warning', field = 'buyer.tin'): VatIssue => ({ document_type: 'sales_invoice', number, field, code: 'required', severity, path: '/sales/invoices/x' })
  it('counts and sorts errors first', () => {
    const list = [issue('INV/2', 'warning'), issue('INV/3', 'error'), issue('INV/1', 'error')]
    expect(countIssues(list)).toEqual({ errors: 2, warnings: 1 })
    expect(sortIssues(list).map((i) => i.number)).toEqual(['INV/1', 'INV/3', 'INV/2'])
  })
  it('maps API deep links to app routes', () => {
    expect(appHref('b1', '/sales/invoices/abc')).toBe('/b/b1/sales/invoices/abc')
    expect(appHref('b1', '/settings/business')).toBe('/b/b1/settings')
  })
})

describe('export errors', () => {
  it('groups Coretax 422 fields per invoice, business first', () => {
    const g = groupExportErrors({ 'INV/2026/12/0002.buyer.tin': 'invalid_tin', 'seller.tin': 'required', 'INV/2026/12/0001.lines.0.unit': 'invalid_unit', 'INV/2026/12/0002.trx_code': 'required' })
    expect(g.map((x) => x.document)).toEqual(['', 'INV/2026/12/0001', 'INV/2026/12/0002'])
    expect(g[0]!.errors).toEqual([{ field: 'seller.tin', code: 'required' }])
    expect(g[2]!.errors).toHaveLength(2)
  })
  it('drops the PPh kind from BPPU keys', () => {
    const g = groupExportErrors({ 'BILL/2026/12/0003.PPH23.counterpart_tin': 'required', 'business.npwp': 'invalid_tin' })
    expect(g).toEqual([
      { document: '', errors: [{ field: 'business.npwp', code: 'invalid_tin' }] },
      { document: 'BILL/2026/12/0003', errors: [{ field: 'counterpart_tin', code: 'required' }] },
    ])
  })
  it('finds a label for nested field paths', () => {
    expect(fieldKey('lines.2.unit')).toBe('vat.field.unit')
    expect(fieldKey('buyer.tin')).toBe('vat.field.buyer.tin')
    expect(fieldKey('supplier.tax_id_number')).toBe('vat.field.supplier.tax_id_number')
    expect(fieldKey('mystery')).toBeNull()
  })
})
