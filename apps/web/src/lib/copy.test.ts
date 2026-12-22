import { describe, expect, it } from 'vitest'
import { newDraftLine } from '../components/purchases/LinesEditor'
import { copyPurchaseLine, copySalesLine, sameGap } from './copy'
import { newLine } from './sales'

describe('sameGap', () => {
  it('keeps the number of days, across a month end', () => {
    expect(sameGap('2026-01-10', '2026-02-09', '2026-02-15')).toBe('2026-03-17')
    expect(sameGap('2026-01-10', '2026-01-10', '2026-02-15')).toBe('2026-02-15')
  })
  it('stays empty without a second date, and never ends before it starts', () => {
    expect(sameGap('2026-01-10', '', '2026-02-15')).toBe('')
    expect(sameGap('2026-01-10', '2026-01-01', '2026-02-15')).toBe('2026-02-15')
  })
})

describe('copied lines', () => {
  it('keeps goods and price but drops ids and links on sales lines', () => {
    const l = { ...newLine(), id: 'l1', item_id: 'i1', qty: '3', unit_price: '5000', quote_line_id: 'q', order_line_id: 'o', delivery_line_id: 'd' }
    const c = copySalesLine(l)
    expect(c).toMatchObject({ item_id: 'i1', qty: '3', unit_price: '5000', quote_line_id: null, order_line_id: null, delivery_line_id: null })
    expect(c.id).toBeUndefined()
    expect(c.key).not.toBe(l.key)
  })
  it('does the same on purchase lines', () => {
    const c = copyPurchaseLine({ ...newDraftLine('account'), id: 'l1', account_id: 'a1', qty: '2', order_line_id: 'o', receipt_line_id: 'r' })
    expect(c).toMatchObject({ line_type: 'account', account_id: 'a1', qty: '2', order_line_id: null, receipt_line_id: null })
    expect(c.id).toBeUndefined()
  })
})
