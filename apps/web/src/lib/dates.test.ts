import { describe, expect, it } from 'vitest'
import { today } from './dates'

describe('today', () => {
  it('is the day in Jakarta, not on the device', () => {
    expect(today(new Date('2026-12-26T16:59:59Z'))).toBe('2026-12-26')
    expect(today(new Date('2026-12-26T17:00:00Z'))).toBe('2026-12-27')
    expect(today(new Date('2026-12-31T20:00:00Z'))).toBe('2027-01-01')
  })
})
