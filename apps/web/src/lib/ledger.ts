import { useQueryClient } from '@tanstack/react-query'
import { useLiveQuery } from '@tanstack/react-db'
import { useEffect, useMemo } from 'react'
import { useLocale, type Locale } from '@notulen/i18n'
import type { SelectOption } from '@notulen/ui'
import { businessCollections } from './collections'
import { useAccounts } from './queries'
import type { AccountRow } from './types'

/** Account name in the current language (name_en falls back to name). */
export function accountName(a: Pick<AccountRow, 'name' | 'name_en'>, locale: Locale): string {
  return locale === 'en' && a.name_en ? a.name_en : a.name
}

/** Live list of the business's accounts from the Electric-synced collection, ordered by code. */
export function useAccountRows(businessId: string) {
  const { accounts } = businessCollections(businessId)
  // Subscribing to the collection itself: a new business means a new collection, so this re-subscribes.
  const live = useLiveQuery(accounts)
  const rows = useMemo(() => [...(live.data as AccountRow[])].sort((a, b) => a.code.localeCompare(b.code)), [live.data])
  return { rows, isReady: live.isReady, isError: live.isLoadingError || live.isSyncError }
}

/**
 * Options for account pickers: postable accounts (not header, not archived).
 * Reads the synced collection; falls back to GET /accounts until it is ready.
 */
export function useAccountOptions(businessId: string, filter?: (a: AccountRow) => boolean): { options: SelectOption[]; byId: Map<string, AccountRow> } {
  const { locale } = useLocale()
  const live = useAccountRows(businessId)
  const fallback = useAccounts(businessId)
  const synced = live.isReady && live.rows.length > 0 ? live.rows : null
  const fetched = fallback.data
  return useMemo(() => {
    const rows: AccountRow[] = synced ?? fetched ?? []
    const byId = new Map(rows.map((r) => [r.id, r]))
    const options = rows
      .filter((a) => !a.is_header && !a.is_archived && (!filter || filter(a)))
      .sort((a, b) => a.code.localeCompare(b.code))
      .map((a) => ({ value: a.id, label: accountName(a, locale), hint: a.code }))
    return { options, byId }
  }, [synced, fetched, locale, filter])
}

/**
 * Keeps computed ledger queries (balances, journals, ledgers) fresh: when a
 * journal entry or account syncs in from Electric, ['biz', id, 'ledger']
 * queries are invalidated. Mounted once in the business shell.
 */
export function useLedgerSyncInvalidation(businessId: string) {
  const qc = useQueryClient()
  useEffect(() => {
    const { journalEntries, accounts } = businessCollections(businessId)
    let timer: ReturnType<typeof setTimeout> | undefined
    const bump = () => {
      clearTimeout(timer)
      timer = setTimeout(() => void qc.invalidateQueries({ queryKey: ['biz', businessId, 'ledger'] }), 300)
    }
    const subs = [journalEntries.subscribeChanges(bump), accounts.subscribeChanges(bump)]
    return () => {
      clearTimeout(timer)
      subs.forEach((s) => s.unsubscribe())
    }
  }, [businessId, qc])
}

export interface AccountNode<T extends AccountRow = AccountRow> {
  account: T
  depth: number
  children: AccountNode<T>[]
}

/** Builds the parent/child tree, ordered by code. Orphans (missing parent) become roots. */
export function buildAccountTree<T extends AccountRow>(rows: T[]): AccountNode<T>[] {
  const nodes = new Map<string, AccountNode<T>>()
  for (const a of rows) nodes.set(a.id, { account: a, depth: 0, children: [] })
  const roots: AccountNode<T>[] = []
  for (const n of nodes.values()) {
    const p = n.account.parent_id ? nodes.get(n.account.parent_id) : undefined
    if (p) p.children.push(n)
    else roots.push(n)
  }
  const sort = (xs: AccountNode<T>[], depth: number) => {
    xs.sort((a, b) => a.account.code.localeCompare(b.account.code))
    for (const x of xs) {
      x.depth = depth
      sort(x.children, depth + 1)
    }
  }
  sort(roots, 0)
  return roots
}

/** Depth-first flattening of the tree, for table rendering. */
export function flattenTree<T extends AccountRow>(nodes: AccountNode<T>[]): AccountNode<T>[] {
  const out: AccountNode<T>[] = []
  const walk = (xs: AccountNode<T>[]) => {
    for (const x of xs) {
      out.push(x)
      walk(x.children)
    }
  }
  walk(nodes)
  return out
}

const knownSources = ['manual', 'opening_balance', 'year_close', 'reversal', 'sales_invoice', 'purchase_bill', 'payment', 'expense', 'reimbursement', 'reimbursement_payment'] as const
export type SourceKey = (typeof knownSources)[number] | 'other'

/** Maps a journal source_type to its i18n key suffix (source.<key>). Modules add theirs here and in the dictionaries. */
export function sourceKey(s: string): SourceKey {
  return (knownSources as readonly string[]).includes(s) ? (s as SourceKey) : 'other'
}
