import { describe, expect, it } from 'vitest'
import { formatRate, isVAT } from './tax'

describe('formatRate', () => {
  it('drops trailing zeros and localises the decimal mark', () => {
    expect(formatRate('12')).toBe('12%')
    expect(formatRate('12.0000')).toBe('12%')
    expect(formatRate('0.50')).toBe('0,5%')
    expect(formatRate('0.50', 'en')).toBe('0.5%')
    expect(formatRate('100')).toBe('100%')
  })
  it('knows VAT kinds', () => {
    expect(isVAT('PPN')).toBe(true)
    expect(isVAT('PPNBM')).toBe(true)
    expect(isVAT('PPH23')).toBe(false)
  })
})
