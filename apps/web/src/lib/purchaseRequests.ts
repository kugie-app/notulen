import { useQuery } from '@tanstack/react-query'
import { fromCents, toCents } from '@notulen/ui'
import { api, biz } from './api'
import type { Impact } from './budgets'
import type { ApprovalStep, ExpenseCategory, PlannedStep, Scope } from './reimbursements'

// Purchase requests (PRO-2026): employees ask, the approval steps decide, and
// the last approval creates the purchase order.

export type PurchaseRequestStatus = 'draft' | 'waiting' | 'returned' | 'rejected' | 'approved'
/** Whether the typed prices are without PPN, before PPN, or include it. */
export type PPN = 'none' | 'excluded' | 'included'
export const PPN_CHOICES: PPN[] = ['none', 'excluded', 'included']

export interface PurchaseRequestRow {
  id: string
  number: string
  user_id: string | null
  user_name: string
  department_id: string | null
  department_name: string
  supplier_id: string | null
  supplier_name: string
  /** The first line */
  title: string
  line_count: number
  status: PurchaseRequestStatus
  total: string
  needed_by: string | null
  submitted_at: string | null
  approved_on: string | null
  created_at: string
  approvers: string[]
  waiting_since: string | null
  note: string
  note_by: string
  can_decide: boolean
  over_budget: boolean
}

export interface PurchaseRequestLine {
  id: string
  description: string
  category_id: string | null
  category_name: string
  account?: string
  qty: string
  unit_id: string | null
  unit_name: string
  unit_price: string
  amount: string
}

export interface QuoteFile {
  id: string
  file_name: string
  content_type?: string
}

export interface PurchaseRequest extends PurchaseRequestRow {
  reason: string
  ppn: PPN
  subtotal: string
  dpp: string
  ppn_total: string
  lines: PurchaseRequestLine[]
  files: QuoteFile[]
  steps: ApprovalStep[]
  order: { id: string | null; status: string } | null
  budget: Impact[]
  can: Record<'edit' | 'withdraw' | 'delete' | 'decide' | 'undo', boolean>
}

export interface PurchaseRequestOptions {
  categories: ExpenseCategory[]
  departments: Array<{ id: string; name: string; head_name: string }>
  department_id: string | null
  suppliers: Array<{ id: string; name: string; ppn: PPN }>
  units: Array<{ id: string; name: string }>
}

export interface PurchaseRequestPreview {
  subtotal: string
  dpp: string
  ppn_total: string
  total: string
  /** PPN is 12% of 11/12 of the price */
  other_base: boolean
  steps: PlannedStep[]
  budget: Impact[]
  /** The limit the total is above, when that decided the steps */
  above: string | null
  over_budget_owner: boolean
}

export const prqKeys = {
  all: (id: string) => ['biz', id, 'purchase-requests'] as const,
  list: (id: string, scope: Scope) => ['biz', id, 'purchase-requests', 'list', scope] as const,
  one: (id: string, docId: string) => ['biz', id, 'purchase-requests', 'one', docId] as const,
  options: (id: string) => ['biz', id, 'purchase-requests', 'options'] as const,
  preview: (id: string, body: unknown) => ['biz', id, 'purchase-requests', 'preview', body] as const,
}

export const usePurchaseRequests = (id: string, scope: Scope) =>
  useQuery({ queryKey: prqKeys.list(id, scope), queryFn: ({ signal }) => api.get<PurchaseRequestRow[]>(biz(id, '/purchase-requests'), { scope, limit: 500 }, signal) })

export const usePurchaseRequest = (id: string, docId: string | undefined) =>
  useQuery({ queryKey: prqKeys.one(id, docId ?? ''), queryFn: ({ signal }) => api.get<PurchaseRequest>(biz(id, `/purchase-requests/${docId}`), undefined, signal), enabled: Boolean(docId) })

export const usePurchaseRequestOptions = (id: string) =>
  useQuery({ queryKey: prqKeys.options(id), queryFn: ({ signal }) => api.get<PurchaseRequestOptions>(biz(id, '/purchase-requests/options'), undefined, signal) })

export type PreviewBody = Pick<PurchaseRequestInput, 'supplier_id' | 'department_id' | 'ppn' | 'lines'>

/** Totals, approvers and budget of the request being typed. */
export const usePurchaseRequestPreview = (id: string, body: PreviewBody) =>
  useQuery({
    queryKey: prqKeys.preview(id, body),
    queryFn: () => api.post<PurchaseRequestPreview>(biz(id, '/purchase-requests/preview'), body),
    placeholderData: (prev) => prev,
    retry: false,
  })

// ---- the editor form ----

export interface PurchaseLineForm {
  key: string
  description: string
  category_id: string | null
  qty: string
  unit_id: string | null
  unit_price: string
}

export interface PurchaseRequestForm {
  supplier_id: string | null
  /** A supplier that isn't a contact yet; approval adds it */
  supplier_name: string
  department_id: string | null
  needed_by: string
  reason: string
  ppn: PPN
  lines: PurchaseLineForm[]
  files: QuoteFile[]
}

export interface PurchaseRequestInput {
  supplier_id: string | null
  supplier_name: string
  department_id: string | null
  needed_by: string
  reason: string
  ppn: PPN
  lines: Array<{ description: string; category_id: string | null; qty: string; unit_id: string | null; unit_price: string }>
  attachment_ids: string[]
}

let seq = 0
export function blankPurchaseLine(over: Partial<PurchaseLineForm> = {}): PurchaseLineForm {
  seq += 1
  return { key: `p${seq}`, description: '', category_id: null, qty: '1', unit_id: null, unit_price: '', ...over }
}

export const isUntouched = (l: PurchaseLineForm): boolean => !l.description.trim() && !l.category_id && !l.unit_price

/** The form for a saved request. A copy leaves the files and the date behind. */
export function toPurchaseForm(r: PurchaseRequest, copy = false): PurchaseRequestForm {
  return {
    supplier_id: r.supplier_id,
    supplier_name: r.supplier_id ? '' : r.supplier_name,
    department_id: r.department_id,
    needed_by: copy ? '' : (r.needed_by ?? '').slice(0, 10),
    reason: r.reason,
    ppn: r.ppn,
    files: copy ? [] : r.files,
    lines: r.lines.map((l) =>
      blankPurchaseLine({
        description: l.description,
        category_id: l.category_id,
        qty: (Number(l.qty) || 0) === 0 ? '' : l.qty,
        unit_id: l.unit_id,
        unit_price: (toCents(l.unit_price) ?? 0n) === 0n ? '' : l.unit_price,
      }),
    ),
  }
}

export function toPurchaseInput(f: PurchaseRequestForm): PurchaseRequestInput {
  return {
    supplier_id: f.supplier_id,
    supplier_name: f.supplier_id ? '' : f.supplier_name.trim(),
    department_id: f.department_id,
    needed_by: f.needed_by,
    reason: f.reason.trim(),
    ppn: f.ppn,
    lines: f.lines.map((l) => ({ description: l.description.trim(), category_id: l.category_id, qty: l.qty || '0', unit_id: l.unit_id, unit_price: l.unit_price || '0' })),
    attachment_ids: f.files.map((x) => x.id),
  }
}

export const isBlankPurchase = (f: PurchaseRequestForm): boolean => !f.supplier_id && !f.supplier_name.trim() && !f.reason.trim() && f.files.length === 0 && f.lines.every(isUntouched)

/** Quantity (4 places) × price (2 places), rounded half up to cents like the server. */
export function lineAmount(qty: string, price: string): string {
  const m = /^(\d+)(?:\.(\d{1,4}))?$/.exec(qty.trim())
  const p = toCents(price || '0')
  if (!m || p === null) return '0.00'
  const q = BigInt(m[1]!) * 10000n + BigInt(((m[2] ?? '') + '0000').slice(0, 4))
  return fromCents((q * p + 5000n) / 10000n)
}
