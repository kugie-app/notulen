import { describe, expect, it } from 'vitest'
import { mergeQueue } from './approvals'
import { addMonths, budgetChanges, budgetForm, isMonth, overBy, percentOf, type BudgetReport } from './budgets'
import { blankPurchaseLine, isBlankPurchase, lineAmount, toPurchaseForm, toPurchaseInput, type PurchaseRequest, type PurchaseRequestForm, type PurchaseRequestRow } from './purchaseRequests'
import type { ReimbursementRow } from './reimbursements'

const form = (over: Partial<PurchaseRequestForm> = {}): PurchaseRequestForm => ({ supplier_id: null, supplier_name: '', department_id: 'd', needed_by: '', reason: '', ppn: 'none', lines: [blankPurchaseLine()], files: [], ...over })

describe('purchase request form', () => {
  it('is blank until something is typed', () => {
    expect(isBlankPurchase(form())).toBe(true)
    expect(isBlankPurchase(form({ reason: 'x' }))).toBe(false)
    expect(isBlankPurchase(form({ lines: [blankPurchaseLine({ unit_price: '1' })] }))).toBe(false)
  })
  it('sends a new supplier by name, a known one by id', () => {
    expect(toPurchaseInput(form({ supplier_name: ' PT A ' }))).toMatchObject({ supplier_id: null, supplier_name: 'PT A' })
    expect(toPurchaseInput(form({ supplier_id: 's', supplier_name: 'PT A' }))).toMatchObject({ supplier_id: 's', supplier_name: '' })
  })
  it('leaves files and the date out of a copy', () => {
    const r = { supplier_id: null, supplier_name: 'PT A', department_id: null, needed_by: '2026-12-31T00:00:00Z', reason: 'r', ppn: 'included', files: [{ id: 'f', file_name: 'a.pdf' }], lines: [{ description: 'x', category_id: 'c', qty: '0', unit_id: null, unit_price: '0' }] } as unknown as PurchaseRequest
    expect(toPurchaseForm(r)).toMatchObject({ needed_by: '2026-12-31', supplier_name: 'PT A', files: [{ id: 'f' }], lines: [{ qty: '', unit_price: '' }] })
    expect(toPurchaseForm(r, true)).toMatchObject({ needed_by: '', files: [] })
  })
  it('multiplies exactly and rounds half up', () => {
    expect(lineAmount('3', '0.10')).toBe('0.30')
    expect(lineAmount('1.5', '33333.33')).toBe('50000.00')
    expect(lineAmount('0.0001', '50')).toBe('0.01')
    expect(lineAmount('', '10')).toBe('0.00')
  })
})

describe('approval queue', () => {
  const rmb = [{ id: 'a', waiting_since: '2026-12-03T00:00:00Z', submitted_at: '2026-12-03T00:00:00Z' }] as ReimbursementRow[]
  const prq = [
    { id: 'b', waiting_since: '2026-12-01T00:00:00Z', submitted_at: '2026-12-01T00:00:00Z' },
    { id: 'c', waiting_since: '2026-12-05T00:00:00Z', submitted_at: '2026-12-05T00:00:00Z' },
  ] as PurchaseRequestRow[]
  it('puts the longest waiting first, across both kinds', () => {
    expect(mergeQueue(rmb, prq, false).map((x) => `${x.kind}:${x.id}`)).toEqual(['purchase:b', 'reimbursement:a', 'purchase:c'])
    expect(mergeQueue(rmb, prq, true).map((x) => x.id)).toEqual(['c', 'a', 'b'])
  })
})

describe('budgets', () => {
  it('steps through months and years', () => {
    expect(addMonths('2026-12', 1)).toBe('2027-01')
    expect(addMonths('2026-01', -1)).toBe('2025-12')
    expect(isMonth('2026-13')).toBe(false)
  })
  it('sends only what changed, and null for a cleared amount', () => {
    const report = { departments: [{ id: 'd', categories: [{ id: 'x', budget: '100.00' }, { id: 'y', budget: '5' }, { id: 'z', budget: null }] }] } as unknown as BudgetReport
    const before = budgetForm(report)
    expect(budgetChanges(before, { ...before, 'd/x': '100' })).toEqual([])
    expect(budgetChanges(before, { ...before, 'd/y': '', 'd/z': '7' })).toEqual([
      { department_id: 'd', category_id: 'y', amount: null },
      { department_id: 'd', category_id: 'z', amount: '7' },
    ])
  })
  it('shows use as a share and how far over', () => {
    expect(percentOf('25', '100')).toBe(25)
    expect(percentOf('250', '100')).toBe(100)
    expect(percentOf('1', '0')).toBe(100)
    expect(percentOf('-1', '10')).toBe(0)
    expect(overBy({ left: '-880000' })).toBe('880000.00')
  })
})
