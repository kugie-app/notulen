import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { fromCents, toCents } from '@notulen/ui'
import { api, biz } from './api'
import { can } from './grants'
import { useAccounts, useBusiness } from './queries'
import { useInvoices, type InvoiceRow } from './sales'
import type { AccountCategory, AccountWithBalance } from './types'
import { periodOf, useWorksheet } from './vat'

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

/** GET /reports/executive-summary: the dashboard's figures in one call (reports:view). */
export interface MonthFigures {
  income: string
  expenses: string
  profit: string
}

export interface ExecutiveSummary {
  as_of: string
  cash_bank: string
  cash_accounts: Array<{ account_id: string; code: string; name: string; balance: string }> | null
  this_month: MonthFigures
  last_month: MonthFigures
  receivables: string
  payables: string
  /** 12 months, oldest first, ending with the as-of month */
  series: Array<MonthFigures & { month: string }> | null
}

export const useExecutiveSummary = (businessId: string, enabled = true) =>
  useQuery({
    // Ledger-derived: a synced journal entry refreshes it.
    queryKey: ['biz', businessId, 'ledger', 'executive-summary'] as const,
    queryFn: ({ signal }) => api.get<ExecutiveSummary>(biz(businessId, '/reports/executive-summary'), undefined, signal),
    enabled,
  })

export type DashboardPeriod = 'month' | 'quarter' | 'year'

/**
 * Income, expenses and profit for the period containing asOf, summed from
 * the 12-month series, and the period before it when the series covers it
 * (the year before is never fully covered, so it is null).
 */
export function periodTotals(series: ExecutiveSummary['series'], period: DashboardPeriod, asOf: string): { current: MonthFigures; previous: MonthFigures | null } {
  const rows = series ?? []
  const [y = 1970, m = 1] = asOf.split('-').map(Number)
  const idx = (yy: number, mm: number) => yy * 12 + (mm - 1)
  const at = idx(y, m)
  const span = period === 'month' ? 1 : period === 'quarter' ? 3 : 12
  const start = period === 'month' ? at : period === 'quarter' ? idx(y, Math.floor((m - 1) / 3) * 3 + 1) : idx(y, 1)
  const sum = (from: number, to: number): MonthFigures | null => {
    let inc = 0n
    let exp = 0n
    let prof = 0n
    let found = 0
    for (const r of rows) {
      const [ry = 0, rm = 1] = r.month.split('-').map(Number)
      const i = idx(ry, rm)
      if (i < from || i > to) continue
      found++
      inc += toCents(r.income) ?? 0n
      exp += toCents(r.expenses) ?? 0n
      prof += toCents(r.profit) ?? 0n
    }
    return found === to - from + 1 ? { income: fromCents(inc), expenses: fromCents(exp), profit: fromCents(prof) } : null
  }
  const current = sum(start, at) ?? { income: '0.00', expenses: '0.00', profit: '0.00' }
  const previous = period === 'year' ? null : sum(start - span, start - span + (at - start))
  return { current, previous }
}

/** Percent change from previous to current, one decimal; null when previous is zero. Uses |previous| so a smaller loss reads as up. */
export function percentChange(current: string, previous: string): { pct: number; trend: 'up' | 'down' | 'none' } | null {
  const c = toCents(current) ?? 0n
  const p = toCents(previous) ?? 0n
  if (p === 0n) return null
  const abs = p < 0n ? -p : p
  const pct = Math.round(Number(((c - p) * 1000n) / abs)) / 10
  return { pct, trend: pct > 0 ? 'up' : pct < 0 ? 'down' : 'none' }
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

/** Latest sales invoices for the "Faktur terbaru" card (sales: GET /sales/invoices). */
export function useRecentInvoices(businessId: string): { items: RecentInvoice[]; isPending: boolean } {
  const grants = useBusiness(businessId).data?.grants
  const enabled = can(grants, 'sales')
  const q = useInvoices(businessId, { limit: 5 }, enabled)
  const items = useMemo(() => (q.data ?? []).slice(0, 5).map(recentInvoice), [q.data])
  return { items, isPending: enabled && q.isPending }
}

export interface RecentInvoice {
  id: string
  number: string
  customer: string
  due: string
  overdue: boolean
  status: 'paid' | 'due' | 'overdue' | 'draft' | 'sent' | 'claimed'
  amount: string
}

/** A sales invoice row as the dashboard card shows it. due is the ISO due date. */
export function recentInvoice(r: InvoiceRow): RecentInvoice {
  const status = r.status === 'paid' ? 'paid' : r.status === 'overdue' ? 'overdue' : r.status === 'draft' ? 'draft' : r.status === 'awaiting_bank' ? 'claimed' : r.status === 'partial' ? 'due' : 'sent'
  return { id: r.id, number: r.number, customer: r.contact_name, due: r.due_date, overdue: r.status === 'overdue', status, amount: r.total }
}

/** Monthly money in and out for the cash-flow chart. */
export function useCashFlowSeries(_businessId: string): { months: Array<{ month: string; in: string; out: string }>; isPending: boolean } {
  return { months: [], isPending: false }
}

/** VAT estimate for the current period, from the live VAT worksheet (tax:view). */
export function useVatEstimate(businessId: string): { output: string; input: string; payable: string } | null {
  const business = useBusiness(businessId).data
  const enabled = Boolean(business?.is_pkp) && can(business?.grants, 'tax')
  const ws = useWorksheet(businessId, periodOf(new Date()), enabled).data
  if (!enabled || !ws) return null
  return { output: ws.output.net_ppn, input: ws.input.net_ppn, payable: ws.net_ppn }
}
