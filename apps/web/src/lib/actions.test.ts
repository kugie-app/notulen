import { describe, expect, it } from 'vitest'
import { actionBand, actionHref, actionState, ageOf, daysUntil, groupActions, knownKind, snoozeDates } from './actions'

describe('actions', () => {
  it('maps server path hints to app routes', () => {
    const id = 'b1'
    const acct = '123e4567-e89b-12d3-a456-426614174000'
    expect(actionHref(id, `/bank/${acct}/reconcile`)).toBe(`/b/b1/bank/${acct}`)
    expect(actionHref(id, '/assets/depreciation')).toBe('/b/b1/assets?run=1')
    expect(actionHref(id, '/settings/lock-date')).toBe('/b/b1/accounting/periods')
    expect(actionHref(id, '/expenses?status=open')).toBe('/b/b1/expenses?status=open')
    expect(actionHref(id, '/bank/giros')).toBe('/b/b1/bank/giros')
    expect(actionHref(id, undefined)).toBeNull()
  })
  it('bands by priority and tone', () => {
    expect(actionBand({ priority: 10, tone: 'negative' })).toBe('late')
    expect(actionBand({ priority: 20, tone: 'warning' })).toBe('soon')
    expect(actionBand({ priority: 30, tone: 'negative' })).toBe('late')
    expect(actionBand({ priority: 50, tone: 'neutral' })).toBe('later')
    expect(actionBand({ priority: 50, tone: 'neutral', due_date: '2026-11-30T00:00:00Z' }, '2026-12-18')).toBe('late')
    const g = groupActions([
      { priority: 50, tone: 'neutral' },
      { priority: 20, tone: 'warning' },
      { priority: 10, tone: 'negative' },
    ])
    expect(g.map((x) => x.band)).toEqual(['late', 'soon', 'later'])
  })
  it('reads the snooze state', () => {
    expect(actionState({})).toBe('open')
    expect(actionState({ snoozed_until: '2026-12-20' })).toBe('snoozed')
    expect(actionState({ dismissed: true, snoozed_until: '2026-12-20' })).toBe('dismissed')
    expect(actionState({ done: true, dismissed: true })).toBe('done')
  })
  it('computes age chips', () => {
    expect(daysUntil('2026-12-20', '2026-12-18')).toBe(2)
    expect(daysUntil('2026-11-18T00:00:00Z', '2026-12-18')).toBe(-30)
    expect(ageOf('2026-12-10', '2026-12-18')).toEqual({ key: 'late', n: 8 })
    expect(ageOf('2026-12-18', '2026-12-18')).toEqual({ key: 'today', n: 0 })
    expect(ageOf('2026-12-25', '2026-12-18')).toEqual({ key: 'left', n: 7 })
    expect(ageOf(undefined, '2026-12-18')).toBeNull()
  })
  it('offers snooze dates skipping weekends', () => {
    // Friday 18 Dec 2026
    const d = snoozeDates(new Date(2026, 11, 18))
    expect(d.map((x) => x.date)).toEqual(['2026-12-19', '2026-12-21', '2026-12-25', '2027-01-04'])
  })
  it('knows its kinds', () => {
    expect(knownKind('bank_unmatched')).toBe('bank_unmatched')
    expect(knownKind('something_else')).toBeNull()
  })
})
