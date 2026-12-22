import type { QueryClient } from '@tanstack/react-query'
import { contactKeys, type Contact } from './contacts'
import { invKeys, type ItemView } from './inventory'

// A record created from a picker has to be selectable at once, before the
// lists are refetched. These put it in every loaded, unsearched list it
// belongs to; the refetch that follows the save brings the server's order.

interface ListFilter {
  type?: string
  q?: string
  archived?: boolean
}

function upsert<T extends { id: string }>(qc: QueryClient, prefix: readonly unknown[], row: T, belongs: (type: string | undefined) => boolean) {
  for (const [key, rows] of qc.getQueriesData<T[]>({ queryKey: prefix })) {
    // Longer keys under the prefix hold other shapes (lists with counts).
    if (!Array.isArray(rows) || key.length !== prefix.length + 1) continue
    const f = (key[prefix.length] ?? {}) as ListFilter
    if (f.q || f.archived || !belongs(f.type)) continue
    qc.setQueryData<T[]>(key, rows.some((r) => r.id === row.id) ? rows.map((r) => (r.id === row.id ? row : r)) : [...rows, row])
  }
}

export function cacheItem(qc: QueryClient, businessId: string, item: ItemView) {
  upsert(qc, invKeys.items(businessId, {}).slice(0, -1), item, (type) => !type || type === item.type)
  qc.setQueryData(invKeys.item(businessId, item.id), item)
}

export function cacheContact(qc: QueryClient, businessId: string, contact: Contact) {
  const is = { customer: contact.is_customer, supplier: contact.is_supplier, employee: contact.is_employee } as Record<string, boolean>
  upsert(qc, contactKeys.list(businessId, {}).slice(0, -1), contact, (type) => !type || Boolean(is[type]))
  qc.setQueryData(contactKeys.one(businessId, contact.id), contact)
}

/** Appends to a plain list (units, categories). */
export function cacheRow<T extends { id: string }>(qc: QueryClient, key: readonly unknown[], row: T) {
  qc.setQueryData<T[]>(key, (rows) => (rows && !rows.some((r) => r.id === row.id) ? [...rows, row] : rows))
}

const norm = (s: string) => s.trim().toLowerCase().replace(/\s+/g, ' ')

/** An existing contact with this name (or company name), to avoid a duplicate. */
export function sameName(contacts: Contact[], name: string): Contact | undefined {
  const n = norm(name)
  return n ? contacts.find((c) => norm(c.name) === n || norm(c.company) === n) : undefined
}
