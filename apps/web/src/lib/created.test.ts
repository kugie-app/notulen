import { QueryClient } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { contactKeys, contactToInput, type Contact } from './contacts'
import { cacheContact, cacheItem, sameName } from './created'
import { invKeys, type ItemView } from './inventory'

const item = (id: string, type = 'service') => ({ id, name: id, type }) as unknown as ItemView
const contact = (id: string, p: Partial<Contact> = {}) => ({ id, name: id, company: '', is_customer: false, is_supplier: false, is_employee: false, ...p }) as Contact
const ids = (qc: QueryClient, key: readonly unknown[]) => (qc.getQueryData(key) as Array<{ id: string }> | undefined)?.map((r) => r.id)

describe('created records', () => {
  it('adds an item to the lists it belongs to, once', () => {
    const qc = new QueryClient()
    const all = invKeys.items('b', {})
    const services = invKeys.items('b', { type: 'service' })
    const stocked = invKeys.items('b', { type: 'inventory' })
    const search = invKeys.items('b', { q: 'x' })
    const archived = invKeys.items('b', { archived: true })
    const other = invKeys.items('other', {})
    for (const k of [all, services, stocked, search, archived, other]) qc.setQueryData(k, [item('old')])
    cacheItem(qc, 'b', item('new'))
    cacheItem(qc, 'b', item('new'))
    expect(ids(qc, all)).toEqual(['old', 'new'])
    expect(ids(qc, services)).toEqual(['old', 'new'])
    for (const k of [stocked, search, archived, other]) expect(ids(qc, k)).toEqual(['old'])
    expect(qc.getQueryData(invKeys.item('b', 'new'))).toMatchObject({ id: 'new' })
  })

  it('adds a contact by role and leaves the list with counts alone', () => {
    const qc = new QueryClient()
    const customers = contactKeys.list('b', { type: 'customer' })
    const suppliers = contactKeys.list('b', { type: 'supplier' })
    const counts = [...contactKeys.list('b', {}), 'counts']
    qc.setQueryData(customers, [])
    qc.setQueryData(suppliers, [contact('s', { is_supplier: true })])
    qc.setQueryData(counts, { rows: [], counts: {} })
    // A supplier that becomes a customer too.
    cacheContact(qc, 'b', contact('s', { is_supplier: true, is_customer: true }))
    expect(ids(qc, customers)).toEqual(['s'])
    expect(qc.getQueryData(suppliers)).toEqual([expect.objectContaining({ id: 's', is_customer: true })])
    expect(qc.getQueryData(counts)).toEqual({ rows: [], counts: {} })
  })

  it('turns a list row into an update body without its balances', () => {
    const row = { ...contact('1'), receivable: '10', payable: '0', last_activity_at: null }
    expect(Object.keys(contactToInput(row))).not.toEqual(expect.arrayContaining(['receivable']))
    expect(contactToInput(row)).not.toHaveProperty('last_activity_at')
  })

  it('finds a contact with the same name', () => {
    const list = [contact('1', { name: 'PT Maju  Jaya' }), contact('2', { name: 'Budi', company: 'CV Sentosa' })]
    expect(sameName(list, ' pt maju jaya ')?.id).toBe('1')
    expect(sameName(list, 'cv sentosa')?.id).toBe('2')
    expect(sameName(list, 'PT Maju')).toBeUndefined()
    expect(sameName(list, '  ')).toBeUndefined()
  })
})
