import { describe, expect, it } from 'vitest'
import { navFor } from '../nav'
import { onlyReimbursements } from './grants'
import { addTier, ageOf, blankLine, formTotal, isBlank, maskedAccount, needsReceipt, payGroups, toForm, toggleStep, toInput, type Reimbursement, type ReimbursementRow } from './reimbursements'
import type { Action, Grants } from './types'

const all: Action[] = ['view', 'create', 'edit', 'delete']
const employee: Grants = { reimbursements: all, sales: [] }

describe('employee navigation', () => {
  it('shows only their own requests, and budgets to a head', () => {
    expect(onlyReimbursements(employee)).toBe(true)
    expect(navFor(employee, false).flatMap((g) => g.items.map((i) => i.label))).toEqual(['nav.myReimbursements', 'nav.purchaseRequests'])
    expect(navFor(employee, true).flatMap((g) => g.items.map((i) => i.label))).toEqual(['nav.approvals', 'nav.myReimbursements', 'nav.budgets', 'nav.purchaseRequests'])
    // Without section labels it is one short list.
    expect(navFor(employee, true)).toHaveLength(1)
  })
  it('keeps the full menu for everyone else', () => {
    const staff: Grants = { ...employee, sales: ['view'] }
    expect(onlyReimbursements(staff)).toBe(false)
    expect(navFor(staff).flatMap((g) => g.items.map((i) => i.label))).toContain('nav.dashboard')
    expect(onlyReimbursements({})).toBe(false)
  })
})

describe('form', () => {
  it('is blank until something is typed or a receipt is there', () => {
    expect(isBlank({ title: ' ', department_id: 'd', lines: [blankLine({ date: '2026-12-01' })] })).toBe(true)
    expect(isBlank({ title: '', department_id: null, lines: [blankLine({ attachment_id: 'a' })] })).toBe(false)
  })
  it('adds amounts exactly and drops the reason once there is a receipt', () => {
    const f = { title: ' Tol ', department_id: null, lines: [blankLine({ amount: '0.1' }), blankLine({ amount: '0.2', attachment_id: 'a', no_receipt_reason: 'x' }), blankLine()] }
    expect(formTotal(f)).toBe('0.30')
    const input = toInput(f)
    expect(input.title).toBe('Tol')
    expect(input.lines[1]!.no_receipt_reason).toBe('')
    expect(input.lines[2]!.amount).toBe('0')
  })
  it('copies the text but not the receipts', () => {
    const r = { title: 'A', department_id: null, lines: [{ date: '2026-12-01T00:00:00Z', category_id: 'c', description: 'd', amount: '5000', attachment_id: 'a', file_name: 'f', content_type: 'image/jpeg', no_receipt_reason: '', duplicate: null }] } as unknown as Reimbursement
    expect(toForm(r).lines[0]!.attachment_id).toBe('a')
    expect(toForm(r, true).lines[0]).toMatchObject({ attachment_id: null, amount: '5000', date: '2026-12-01' })
  })
  it('needs a receipt only above the limit', () => {
    expect(needsReceipt('50000', '50000')).toBe(false)
    expect(needsReceipt('50000.01', '50000')).toBe(true)
  })
})

describe('payment groups', () => {
  const row = (id: string, user: string, status: string) => ({ id, user_id: user, user_name: user, status, total: '1', payout: { bank: '', account: '', account_name: '' } }) as ReimbursementRow
  it('puts one person in one group and skips what is not approved', () => {
    const g = payGroups([row('1', 'B', 'approved'), row('2', 'A', 'approved'), row('3', 'B', 'approved'), row('4', 'A', 'waiting')])
    expect(g.map((x) => [x.name, x.rows.map((r) => r.id)])).toEqual([
      ['A', ['2']],
      ['B', ['1', '3']],
    ])
  })
})

describe('small helpers', () => {
  it('masks accounts and measures waiting time', () => {
    expect(maskedAccount('BCA', '000 000-4821')).toBe('BCA •••• 4821')
    expect(maskedAccount('BCA', '')).toBe('')
    const now = Date.parse('2026-12-20T12:00:00Z')
    expect(ageOf('2026-12-20T11:59:40Z', now).unit).toBe('now')
    expect(ageOf('2026-12-20T10:00:00Z', now)).toEqual({ unit: 'hours', n: 2 })
    expect(ageOf('2026-12-17T12:00:00Z', now)).toEqual({ unit: 'days', n: 3 })
  })
  it('keeps steps in order and the open-ended limit last', () => {
    expect(toggleStep(['owner'], 'head')).toEqual(['head', 'owner'])
    expect(toggleStep(['head', 'owner'], 'head')).toEqual(['owner'])
    expect(addTier([{ up_to: '5', steps: ['head'] }, { up_to: null, steps: ['owner'] }]).map((t) => t.up_to)).toEqual(['5', '', null])
  })
})
