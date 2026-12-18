import { describe, expect, it } from 'vitest'
import { docStatusKey, docStatusTone, pageRange, qtyByItem, stockSourceKey } from './inventory'
import { formatQty, parseQty, qtyDiff, qtyNumber } from './qty'

describe('formatQty', () => {
  it('drops trailing zeros and groups thousands Indonesian style', () => {
    expect(formatQty('1250.5000')).toBe('1.250,5')
    expect(formatQty('1250.0000')).toBe('1.250')
    expect(formatQty('0.2500')).toBe('0,25')
  })
  it('uses English separators for en', () => {
    expect(formatQty('1250.5000', 'en')).toBe('1,250.5')
    expect(formatQty('1234567', 'en')).toBe('1,234,567')
  })
  it('keeps the sign and accepts numbers', () => {
    expect(formatQty('-12.5000')).toBe('-12,5')
    expect(formatQty(3)).toBe('3')
  })
  it('shows a dash for empty or invalid values', () => {
    expect(formatQty(null)).toBe('–')
    expect(formatQty(undefined)).toBe('–')
    expect(formatQty('')).toBe('–')
    expect(formatQty('abc')).toBe('–')
  })
})

describe('parseQty', () => {
  it('reads "," as the decimal mark and "." as thousands', () => {
    expect(parseQty('1.250,5')).toBe('1250.5')
    expect(parseQty('12,25')).toBe('12.25')
  })
  it('reads a lone "." with 1-4 digits as a decimal point', () => {
    expect(parseQty('12.5')).toBe('12.5')
    expect(parseQty('0.25')).toBe('0.25')
    expect(parseQty('1250.5')).toBe('1250.5')
  })
  it('reads "1.250" as a thousands group', () => {
    expect(parseQty('1.250')).toBe('1250')
    expect(parseQty('1.250.000')).toBe('1250000')
  })
  it('keeps the minus sign except for zero', () => {
    expect(parseQty('-3')).toBe('-3')
    expect(parseQty('-0')).toBe('0')
  })
  it('strips leading zeros and spaces', () => {
    expect(parseQty(' 007 ')).toBe('7')
    expect(parseQty('1 250')).toBe('1250')
  })
  it('rejects garbage and more than 4 decimals', () => {
    expect(parseQty('')).toBeNull()
    expect(parseQty('abc')).toBeNull()
    expect(parseQty('1,23456')).toBeNull()
    expect(parseQty('1,2,3')).toBeNull()
  })
  it('round-trips with formatQty', () => {
    for (const v of ['1250.5', '0.25', '1000000', '-7.125']) expect(parseQty(formatQty(v))).toBe(v)
  })
})

describe('qtyNumber', () => {
  it('parses decimal strings and falls back to 0', () => {
    expect(qtyNumber('12.5000')).toBe(12.5)
    expect(qtyNumber(null)).toBe(0)
    expect(qtyNumber('x')).toBe(0)
  })
})

describe('qtyByItem', () => {
  it('sums quantities per item exactly', () => {
    const m = qtyByItem([
      { item_id: 'a', qty: '0.1000' },
      { item_id: 'a', qty: '0.2000' },
      { item_id: 'b', qty: '-5.0000' },
      { item_id: 'b', qty: '2.5000' },
    ])
    expect(m.get('a')).toBe('0.3000')
    expect(m.get('b')).toBe('-2.5000')
  })
})

describe('document helpers', () => {
  it('maps statuses to tones and known keys', () => {
    expect(docStatusTone('posted')).toBe('positive')
    expect(docStatusTone('in_transit')).toBe('warning')
    expect(docStatusTone('void')).toBe('faint')
    expect(docStatusKey('received')).toBe('received')
    expect(docStatusKey('weird')).toBe('draft')
  })
  it('falls back to "other" for unknown stock sources', () => {
    expect(stockSourceKey('stock_count')).toBe('stock_count')
    expect(stockSourceKey('pos_sale')).toBe('other')
  })
})

describe('qtyDiff', () => {
  it('subtracts exactly', () => {
    expect(qtyDiff('10', '12.5')).toBe('-2.5')
    expect(qtyDiff('0.3', '0.1')).toBe('0.2')
    expect(qtyDiff('5.0000', '5')).toBe('0')
    expect(qtyDiff('x', '1')).toBeNull()
  })
})

describe('pageRange', () => {
  it('gives the first and last row of a page', () => {
    expect(pageRange(0, 50, 120)).toEqual({ first: 1, last: 50, pages: 3 })
    expect(pageRange(2, 50, 120)).toEqual({ first: 101, last: 120, pages: 3 })
    expect(pageRange(0, 50, 0)).toEqual({ first: 0, last: 0, pages: 1 })
  })
})
