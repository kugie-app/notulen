import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { runEach, sameContact, splitIds } from './bulk'

describe('runEach', () => {
  it('goes on after a failure', async () => {
    const r = await runEach([1, 2, 3], async (n) => {
      if (n === 2) throw new ApiError(409, 'invoice_paid', '')
    })
    expect(r.done).toEqual([1, 3])
    expect(r.failed.map((f) => f.item)).toEqual([2])
    expect(r.skipped).toEqual([])
  })
  it('stops when the rest would fail too', async () => {
    const tried: number[] = []
    const r = await runEach([1, 2, 3], async (n) => {
      tried.push(n)
      if (n === 2) throw new ApiError(402, 'email_limit_reached', '')
    })
    expect(tried).toEqual([1, 2])
    expect(r.done).toEqual([1])
    expect(r.skipped).toEqual([3])
  })
})

describe('selection', () => {
  it('finds the shared contact', () => {
    const id = (r: { c: string }) => r.c
    expect(sameContact([{ c: 'a' }, { c: 'a' }], id)).toBe('a')
    expect(sameContact([{ c: 'a' }, { c: 'b' }], id)).toBeNull()
    expect(sameContact([], id)).toBeNull()
  })
  it('splits ids', () => {
    expect(splitIds('a,b')).toEqual(['a', 'b'])
    expect(splitIds(undefined)).toEqual([])
  })
})
