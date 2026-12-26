import { useQuery } from '@tanstack/react-query'
import { fromCents, isoDate, toCents } from '@notulen/ui'
import { api, biz, isApiError } from './api'
import { today } from './dates'

// Budgets per department and expense category (PRO-2026).

/** What a request does to one budget. The amounts are only there for people who may see the budget. */
export interface Impact {
  category_id: string
  category_name: string
  over: boolean
  month?: string
  budget?: string
  /** Spent and reserved before this request */
  used?: string
  this?: string
  /** After this request; negative when over */
  left?: string
}

export interface BudgetRow {
  id: string
  name: string
  budget: string | null
  spent: string
  reserved: string
  left: string | null
}

export interface BudgetDepartment extends BudgetRow {
  head_name: string
  categories: BudgetRow[]
}

export interface BudgetReport {
  /** YYYY-MM */
  month: string
  total: BudgetRow
  departments: BudgetDepartment[]
  can_edit: boolean
}

export interface BudgetItem {
  department_id: string
  category_id: string
  amount: string | null
}

export const budgetKeys = {
  all: (id: string) => ['biz', id, 'budgets'] as const,
  month: (id: string, month: string) => ['biz', id, 'budgets', month] as const,
}

export const useBudgets = (id: string, month: string) =>
  useQuery({
    queryKey: budgetKeys.month(id, month),
    queryFn: ({ signal }) => api.get<BudgetReport>(biz(id, '/budgets'), { month }, signal),
    retry: (n, e) => n < 2 && !(isApiError(e) && e.status < 500 && e.status !== 0),
  })

export const isMonth = (s: unknown): s is string => typeof s === 'string' && /^\d{4}-(0[1-9]|1[0-2])$/.test(s)

export const thisMonth = (): string => today().slice(0, 7)

/** "2026-12", 1 → "2027-01". */
export function addMonths(month: string, n: number): string {
  const [y = 0, m = 1] = month.split('-').map(Number)
  return isoDate(new Date(y, m - 1 + n, 1)).slice(0, 7)
}

const cents = (v: string | null | undefined) => toCents(v) ?? 0n

/** Whole percent of part in budget, for a bar. Without a budget anything spent fills it. */
export function percentOf(part: string | undefined, budget: string | null | undefined): number {
  const p = cents(part)
  const b = cents(budget)
  if (p <= 0n) return 0
  if (b <= 0n) return 100
  return Math.min(100, Number((p * 1000n) / b) / 10)
}

/** How much a request goes over, as a positive amount. */
export const overBy = (i: Pick<Impact, 'left'>): string => fromCents(-cents(i.left))

/** One amount for each department and category being edited: "department/category" → "" or a decimal. */
export type BudgetForm = Record<string, string>

export const budgetKey = (department: string, category: string): string => `${department}/${category}`

export function budgetForm(r: BudgetReport): BudgetForm {
  const out: BudgetForm = {}
  for (const d of r.departments) for (const c of d.categories) if (c.budget !== null) out[budgetKey(d.id, c.id)] = c.budget
  return out
}

/** Only what changed, so the other amounts keep the month they started in. An emptied field stops the budget. */
export function budgetChanges(before: BudgetForm, after: BudgetForm): BudgetItem[] {
  const out: BudgetItem[] = []
  for (const k of new Set([...Object.keys(before), ...Object.keys(after)])) {
    const a = before[k] ?? ''
    const b = after[k] ?? ''
    if (a === b || (a !== '' && b !== '' && toCents(a) === toCents(b))) continue
    const [department_id = '', category_id = ''] = k.split('/')
    out.push({ department_id, category_id, amount: b === '' ? null : b })
  }
  return out
}
