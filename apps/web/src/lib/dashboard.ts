import { useMemo } from 'react'
import { fromCents, toCents } from '@notulen/ui'
import { useAccounts } from './queries'
import type { AccountCategory, AccountWithBalance } from './types'

function sumCategory(accounts: AccountWithBalance[], cats: AccountCategory[]): bigint {
  let s = 0n
  for (const a of accounts) if (!a.is_header && cats.includes(a.category)) s += toCents(a.balance) ?? 0n
  return s
}

/**
 * Figures the ledger can already give, from GET /accounts (balances in each
 * account's normal direction, up to today).
 */
export function useLedgerSummary(businessId: string) {
  const q = useAccounts(businessId)
  const data = useMemo(() => {
    const accts = q.data ?? []
    const cashAccounts = accts.filter((a) => a.category === 'cash_bank' && !a.is_header && !a.is_archived)
    const cash = sumCategory(accts, ['cash_bank'])
    const income = sumCategory(accts, ['revenue', 'other_income'])
    const costs = sumCategory(accts, ['cogs', 'expense', 'other_expense'])
    return {
      cash: fromCents(cash),
      cashAccounts,
      receivable: fromCents(sumCategory(accts, ['receivable'])),
      payable: fromCents(sumCategory(accts, ['payable'])),
      /** Profit since the last year-end close (P&L accounts are zeroed by the close). */
      profit: fromCents(income - costs),
    }
  }, [q.data])
  return { ...q, summary: data }
}

// TODO(sales, purchases, bank, tax modules): the hooks below return empty
// placeholders until those modules exist. Replace their bodies; the
// dashboard already renders their results.

export interface DashboardAction {
  key: string
  title: string
  detail: string
  action: string
  tone: 'negative' | 'warning' | 'neutral' | 'carbon'
  to?: string
}

/** Items for the "Perlu tindakan" card (overdue invoices, unmatched bank lines, VAT due...). */
export function useDashboardActions(_businessId: string): { items: DashboardAction[]; isPending: boolean } {
  return { items: [], isPending: false }
}

/** Latest sales invoices for the "Faktur terbaru" card. */
export function useRecentInvoices(_businessId: string): { items: Array<{ id: string; number: string; customer: string; due: string; overdue: boolean; status: 'paid' | 'due' | 'overdue' | 'draft' | 'sent'; amount: string }>; isPending: boolean } {
  return { items: [], isPending: false }
}

/** Monthly money in and out for the cash-flow chart. */
export function useCashFlowSeries(_businessId: string): { months: Array<{ month: string; in: string; out: string }>; isPending: boolean } {
  return { months: [], isPending: false }
}

/** VAT estimate for the current period. */
export function useVatEstimate(_businessId: string): { output: string; input: string; payable: string } | null {
  return null
}
