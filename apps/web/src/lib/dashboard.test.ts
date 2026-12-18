import { describe, expect, it } from 'vitest'
import { percentChange, periodTotals, type ExecutiveSummary } from './dashboard'

const series: NonNullable<ExecutiveSummary['series']> = Array.from({ length: 12 }, (_, i) => {
  const d = new Date(2026, i, 1)
  const month = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`
  return { month, income: `${(i + 1) * 100}.00`, expenses: '50.00', profit: `${(i + 1) * 100 - 50}.00` }
})

describe('periodTotals', () => {
  it('sums the month and the month before', () => {
    const r = periodTotals(series, 'month', '2026-12-18')
    expect(r.current.income).toBe('1200.00')
    expect(r.previous?.income).toBe('1100.00')
  })
  it('sums the quarter to date and the same span of the quarter before', () => {
    const r = periodTotals(series, 'quarter', '2026-11-05')
    expect(r.current.income).toBe('2100.00') // Oct + Nov
    expect(r.previous?.income).toBe('1500.00') // Jul + Aug
  })
  it('has no previous year', () => {
    const r = periodTotals(series, 'year', '2026-12-31')
    expect(r.current.expenses).toBe('600.00')
    expect(r.previous).toBeNull()
  })
  it('returns no previous period outside the series', () => {
    expect(periodTotals(series, 'month', '2026-01-10').previous).toBeNull()
    expect(periodTotals(null, 'month', '2026-01-10').current.income).toBe('0.00')
  })
})

describe('percentChange', () => {
  it('computes the change', () => {
    expect(percentChange('150.00', '100.00')).toEqual({ pct: 50, trend: 'up' })
    expect(percentChange('50.00', '100.00')).toEqual({ pct: -50, trend: 'down' })
    expect(percentChange('-50.00', '-100.00')).toEqual({ pct: 50, trend: 'up' })
    expect(percentChange('10.00', '0.00')).toBeNull()
  })
})
