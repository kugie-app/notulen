import { createCollection } from '@tanstack/react-db'
import { electricCollectionOptions } from '@tanstack/electric-db-collection'
import { API_URL } from './env'
import type { AccountRow, JournalEntryRow } from './types'

/**
 * Electric-synced TanStack DB collections, one set per business. Rows come
 * through the API's authorising shape proxy:
 *   GET {API}/api/v1/businesses/{id}/shapes/{table}
 * which checks the session and the module grant and forces business_id.
 *
 * To sync another table: expose it on the server (app.SyncTable +
 * shapes.TableModule), add its row type to lib/types.ts, then add a
 * collection below with shapeCollection<Row>(businessId, 'table').
 */

const credentialsFetch: typeof fetch = (input, init) => fetch(input, { ...init, credentials: 'include' })

export function shapeUrl(businessId: string, table: string): string {
  return `${API_URL}/api/v1/businesses/${businessId}/shapes/${table}`
}

function shapeCollection<T extends { id: string }>(businessId: string, table: string) {
  return createCollection(
    electricCollectionOptions<T>({
      id: `${table}:${businessId}`,
      getKey: (row) => row.id,
      shapeOptions: {
        url: shapeUrl(businessId, table),
        fetchClient: credentialsFetch,
        // Keep numerics, dates and timestamps as strings: amounts are never floats.
        parser: {
          int8: (v: string) => Number(v),
        },
        onError: (error) => {
          const status = (error as { status?: number }).status
          // Signed out or no access: stop. Anything else: keep retrying with backoff.
          if (status === 401 || status === 403 || status === 404) return
          return {}
        },
      },
    }),
  )
}

function create(businessId: string) {
  return {
    accounts: shapeCollection<AccountRow>(businessId, 'accounts'),
    journalEntries: shapeCollection<JournalEntryRow>(businessId, 'journal_entries'),
  }
}

export type BusinessCollections = ReturnType<typeof create>

const cache = new Map<string, BusinessCollections>()

/** The synced collections for a business, created on first use and kept for the session. */
export function businessCollections(businessId: string): BusinessCollections {
  let c = cache.get(businessId)
  if (!c) {
    c = create(businessId)
    cache.set(businessId, c)
  }
  return c
}

/** Stops syncing and drops every collection, e.g. on sign-out. */
export async function clearCollections(): Promise<void> {
  const all = [...cache.values()]
  cache.clear()
  await Promise.all(all.flatMap((c) => Object.values(c).map((col) => (col as { cleanup: () => Promise<void> }).cleanup())))
}
