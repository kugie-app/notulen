import { describe, expect, it } from 'vitest'
import { formatIDR, formatIDRShort, fromCents, groupThousands, parseIDR, sumAmounts, toCents } from './money'

describe('formatIDR', () => {
  it('groups thousands with dots and prefixes Rp', () => {
    expect(formatIDR('186420000')).toBe('Rp 186.420.000')
    expect(formatIDR('186420000.00')).toBe('Rp 186.420.000')
    expect(formatIDR(0)).toBe('Rp 0')
    expect(formatIDR('999')).toBe('Rp 999')
    expect(formatIDR('1000')).toBe('Rp 1.000')
  })
  it('shows cents with a comma only when present', () => {
    expect(formatIDR('1500.5')).toBe('Rp 1.500,50')
    expect(formatIDR('1500.05')).toBe('Rp 1.500,05')
    expect(formatIDR('1500', { fraction: 'always' })).toBe('Rp 1.500,00')
  })
  it('formats negatives with a leading minus', () => {
    expect(formatIDR('-16170000')).toBe('-Rp 16.170.000')
    expect(formatIDR('-0.00')).toBe('Rp 0')
  })
  it('can drop the symbol, sign positives and round to rupiah', () => {
    expect(formatIDR('15800000', { symbol: false })).toBe('15.800.000')
    expect(formatIDR('15800000', { signed: true })).toBe('+Rp 15.800.000')
    expect(formatIDR('1234.50', { fraction: 'never' })).toBe('Rp 1.235')
    expect(formatIDR('1234.49', { fraction: 'never' })).toBe('Rp 1.234')
  })
  it('rounds extra decimals half up without floats', () => {
    expect(formatIDR('0.005')).toBe('Rp 0,01')
    expect(formatIDR('99999999999999999.995')).toBe('Rp 100.000.000.000.000.000')
  })
  it('handles empty and invalid input', () => {
    expect(formatIDR(null)).toBe('–')
    expect(formatIDR('abc')).toBe('–')
    expect(formatIDR('', { empty: '' })).toBe('')
  })
})

describe('parseIDR', () => {
  it('reads Indonesian formatted amounts', () => {
    expect(parseIDR('Rp 1.234.567,89')).toBe('1234567.89')
    expect(parseIDR('1.234.567')).toBe('1234567.00')
    expect(parseIDR('1234567')).toBe('1234567.00')
    expect(parseIDR('12,5')).toBe('12.50')
    expect(parseIDR(',5')).toBe('0.50')
    expect(parseIDR('rp15.800.000')).toBe('15800000.00')
  })
  it('reads negatives', () => {
    expect(parseIDR('-Rp 1.000')).toBe('-1000.00')
    expect(parseIDR('Rp -1.000')).toBe('-1000.00')
    expect(parseIDR('(1.000)')).toBe('-1000.00')
  })
  it('rejects things that are not amounts', () => {
    expect(parseIDR('')).toBeNull()
    expect(parseIDR('abc')).toBeNull()
    expect(parseIDR('1,2,3')).toBeNull()
    expect(parseIDR('12.34')).toBeNull()
    expect(parseIDR(null)).toBeNull()
  })
  it('round-trips with formatIDR', () => {
    for (const v of ['0.00', '1.00', '1234567.89', '-42.10', '1000000000000.00']) {
      expect(parseIDR(formatIDR(v))).toBe(v)
    }
  })
})

describe('cents helpers', () => {
  it('converts both ways', () => {
    expect(toCents('1234.5')).toBe(123450n)
    expect(toCents('-0.01')).toBe(-1n)
    expect(toCents(12)).toBe(1200n)
    expect(toCents('x')).toBeNull()
    expect(fromCents(123450n)).toBe('1234.50')
    expect(fromCents(-5n)).toBe('-0.05')
  })
  it('sums exactly', () => {
    expect(sumAmounts(['0.1', '0.2'])).toBe('0.30')
    expect(sumAmounts(['1000000.00', '', null, '-250.25'])).toBe('999749.75')
  })
  it('groups digits', () => {
    expect(groupThousands('1234567')).toBe('1.234.567')
    expect(groupThousands('000123')).toBe('123')
  })
  it('shortens large amounts', () => {
    expect(formatIDRShort('226000000')).toBe('Rp 226 jt')
    expect(formatIDRShort('226000000', 'en')).toBe('Rp 226M')
    expect(formatIDRShort('1500000000')).toBe('Rp 1,5 M')
  })
})
