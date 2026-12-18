import { describe, expect, it } from 'vitest'
import { chartScale, linePath } from './chart'

describe('chart', () => {
  const o = { x0: 0, x1: 100, top: 0, base: 100, n: 3 }
  it('scales max to the top and zero to the base', () => {
    const s = chartScale([0, 50, 100], o)
    expect(s.x(0)).toBe(0)
    expect(s.x(2)).toBe(100)
    expect(s.y(100)).toBe(0)
    expect(s.y(0)).toBe(100)
  })
  it('keeps negatives above the bottom', () => {
    const s = chartScale([-100, 100], { ...o, n: 2 })
    expect(s.y(0)).toBe(50)
    expect(s.y(-100)).toBe(100)
  })
  it('draws a path', () => {
    const s = chartScale([0, 50, 100], o)
    expect(linePath([0, 50, 100], s)).toBe('M0 100 L50 50 L100 0')
    expect(linePath([], s)).toBe('')
  })
  it('handles flat zero series', () => {
    const s = chartScale([0, 0], { ...o, n: 2 })
    expect(s.y(0)).toBe(100)
  })
})
