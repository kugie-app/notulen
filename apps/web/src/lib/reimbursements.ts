import { useQuery } from '@tanstack/react-query'
import { sumAmounts, toCents } from '@notulen/ui'
import { api, biz } from './api'
import type { Impact } from './budgets'

// Reimbursements (PRO-2026): employees' receipts, their approval and payment.

export type ReimbursementStatus = 'draft' | 'waiting' | 'returned' | 'rejected' | 'approved' | 'paid'
export type StepKind = 'head' | 'finance' | 'owner'
export const STEP_KINDS: StepKind[] = ['head', 'finance', 'owner']

export interface Payout {
  bank: string
  account: string
  account_name: string
}

export interface ReimbursementRow {
  id: string
  number: string
  user_id: string | null
  user_name: string
  department_id: string | null
  department_name: string
  title: string
  status: ReimbursementStatus
  total: string
  submitted_at: string | null
  approved_on: string | null
  paid_on: string | null
  created_at: string
  receipts: number
  approvers: string[]
  waiting_since: string | null
  note: string
  note_by: string
  payout: Payout
  can_decide: boolean
  /** How it was when the request was sent */
  over_budget: boolean
}

export interface ReimbursementLine {
  id: string
  date: string | null
  category_id: string | null
  category_name: string
  account_id?: string | null
  account_code?: string
  account_name?: string
  description: string
  amount: string
  attachment_id: string | null
  file_name: string
  content_type: string
  no_receipt_reason: string
  duplicate: { id: string | null; number: string } | null
}

export interface ApprovalStep {
  id: string
  round: number
  position: number
  kind: StepKind
  status: 'pending' | 'waiting' | 'approved' | 'returned' | 'rejected' | 'cancelled'
  decided_by: string | null
  decided_by_name: string
  decided_at: string | null
  note: string
  approvers: string[]
}

export interface Reimbursement extends ReimbursementRow {
  lines: ReimbursementLine[]
  steps: ApprovalStep[]
  journal: Array<{ entry_id: string; number: string; date: string; source: string; account: string; debit: string; credit: string }>
  payment: { id: string; number: string; date: string; amount: string; account_name?: string; payout_bank: string; payout_account: string } | null
  /** The effect on the department's budgets while it waits */
  budget: Impact[]
  can: Record<'edit' | 'withdraw' | 'delete' | 'decide' | 'undo' | 'accounts' | 'pay' | 'void_payment', boolean>
}

export interface ExpenseCategory {
  id: string
  name: string
  account_id?: string
  account_code?: string
  account_name?: string
}

export interface ReimbursementOptions {
  categories: ExpenseCategory[]
  departments: Array<{ id: string; name: string; head_name: string }>
  department_id: string | null
  receipt_required_over: string
  payout: Payout
}

export interface PlannedStep {
  kind: StepKind
  approvers: string[]
}

export interface ReimbursementCounts {
  approvals: number
  returned: number
  returned_purchases: number
  payable: number
  approver: boolean
}

export interface Department {
  id: string
  name: string
  head_user_id: string | null
  head_name: string
  member_ids: string[]
}

export interface Tier {
  up_to: string | null
  steps: StepKind[]
}

export interface ApprovalSettings {
  reimbursement_tiers: Tier[]
  purchase_tiers: Tier[]
  receipt_required_over: string
  over_budget_owner: boolean
  remind_approvers: boolean
}

export type Scope = 'mine' | 'approvals' | 'decided' | 'all'

export const rmbKeys = {
  all: (id: string) => ['biz', id, 'reimbursements'] as const,
  list: (id: string, scope: Scope) => ['biz', id, 'reimbursements', 'list', scope] as const,
  one: (id: string, docId: string) => ['biz', id, 'reimbursements', 'one', docId] as const,
  counts: (id: string) => ['biz', id, 'reimbursements', 'counts'] as const,
  options: (id: string) => ['biz', id, 'reimbursements', 'options'] as const,
  preview: (id: string, body: unknown) => ['biz', id, 'reimbursements', 'preview', body] as const,
  departments: (id: string) => ['biz', id, 'departments'] as const,
  categories: (id: string) => ['biz', id, 'expense-categories'] as const,
  settings: (id: string) => ['biz', id, 'approval-settings'] as const,
}

/** Everything a decision or payment can change. */
export const rmbChanged = (id: string) => [rmbKeys.all(id), ['biz', id, 'budgets'], ['biz', id, 'ledger'], ['biz', id, 'actions'], ['biz', id, 'bank']]

export const useReimbursements = (id: string, scope: Scope, enabled = true) =>
  useQuery({ queryKey: rmbKeys.list(id, scope), queryFn: ({ signal }) => api.get<ReimbursementRow[]>(biz(id, '/reimbursements'), { scope, limit: 500 }, signal), enabled })

export const useReimbursement = (id: string, docId: string | undefined) =>
  useQuery({ queryKey: rmbKeys.one(id, docId ?? ''), queryFn: ({ signal }) => api.get<Reimbursement>(biz(id, `/reimbursements/${docId}`), undefined, signal), enabled: Boolean(docId) })

export const useReimbursementCounts = (id: string, enabled: boolean) =>
  useQuery({ queryKey: rmbKeys.counts(id), queryFn: ({ signal }) => api.get<ReimbursementCounts>(biz(id, '/reimbursements/counts'), undefined, signal), enabled, refetchInterval: 60_000 })

export const useReimbursementOptions = (id: string, enabled = true) =>
  useQuery({ queryKey: rmbKeys.options(id), queryFn: ({ signal }) => api.get<ReimbursementOptions>(biz(id, '/reimbursements/options'), undefined, signal), enabled })

/** Who would approve the request being typed, and whether it fits the budget. */
export const useReimbursementPreview = (id: string, body: { department_id: string | null; lines: Array<{ category_id: string | null; amount: string }> }) =>
  useQuery({
    queryKey: rmbKeys.preview(id, body),
    queryFn: () => api.post<{ steps: PlannedStep[]; budget: Impact[] }>(biz(id, '/reimbursements/preview'), body),
    placeholderData: (prev) => prev,
    retry: false,
  })

export const useDepartments = (id: string) => useQuery({ queryKey: rmbKeys.departments(id), queryFn: ({ signal }) => api.get<Department[]>(biz(id, '/departments'), undefined, signal) })
export const useExpenseCategories = (id: string) => useQuery({ queryKey: rmbKeys.categories(id), queryFn: ({ signal }) => api.get<ExpenseCategory[]>(biz(id, '/expense-categories'), undefined, signal) })
export const useApprovalSettings = (id: string) => useQuery({ queryKey: rmbKeys.settings(id), queryFn: ({ signal }) => api.get<ApprovalSettings>(biz(id, '/approval-settings'), undefined, signal) })

/** A short-lived link to a receipt. Refetched before the server's 10 minutes run out. */
export const useReceiptUrl = (id: string, attachmentId: string | null | undefined) =>
  useQuery({
    queryKey: ['biz', id, 'receipt-url', attachmentId],
    queryFn: ({ signal }) => api.get<{ url: string }>(biz(id, `/attachments/${attachmentId}/download`), undefined, signal),
    enabled: Boolean(attachmentId),
    staleTime: 8 * 60_000,
    gcTime: 9 * 60_000,
    select: (d) => d.url,
  })

export const isPdf = (contentType: string, name = '') => contentType === 'application/pdf' || name.toLowerCase().endsWith('.pdf')

/** The step to decide now; its id goes with the decision so a double click can't approve twice. */
export const waitingStep = (r: Pick<Reimbursement, 'steps'>): ApprovalStep | undefined => r.steps.find((s) => s.status === 'waiting')

export const firstName = (name: string): string => name.trim().split(/\s+/)[0] ?? ''

export const initials = (name: string): string =>
  name
    .split(/[\s@.]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((p) => p[0]!.toUpperCase())
    .join('')

/** "BCA 000 000 4821" → "BCA •••• 4821". Empty when there is no account number. */
export function maskedAccount(bank: string, account: string): string {
  const d = account.replace(/\D/g, '')
  if (!d) return ''
  return `${bank} •••• ${d.slice(-4)}`.trim()
}

export interface Age {
  unit: 'now' | 'minutes' | 'hours' | 'days'
  n: number
}

export function ageOf(since: string | null, now = Date.now()): Age {
  const min = since ? Math.max(0, Math.floor((now - new Date(since).getTime()) / 60_000)) : 0
  if (min < 1) return { unit: 'now', n: 0 }
  if (min < 60) return { unit: 'minutes', n: min }
  if (min < 48 * 60) return { unit: 'hours', n: Math.floor(min / 60) }
  return { unit: 'days', n: Math.floor(min / (24 * 60)) }
}

export interface PayGroup {
  key: string
  name: string
  payout: Payout
  rows: ReimbursementRow[]
}

/** Approved requests by person: each person gets one payment. */
export function payGroups(rows: ReimbursementRow[]): PayGroup[] {
  const by = new Map<string, PayGroup>()
  for (const r of rows) {
    if (r.status !== 'approved') continue
    const key = r.user_id ?? ''
    const g = by.get(key)
    if (g) g.rows.push(r)
    else by.set(key, { key, name: r.user_name, payout: r.payout, rows: [r] })
  }
  return [...by.values()].sort((a, b) => a.name.localeCompare(b.name))
}

export const totalOf = (rows: Array<{ total: string }>): string => sumAmounts(rows.map((r) => r.total))

// ---- the editor form ----

export interface LineForm {
  key: string
  date: string
  category_id: string | null
  description: string
  amount: string
  attachment_id: string | null
  file_name: string
  content_type: string
  no_receipt_reason: string
  duplicate: ReimbursementLine['duplicate']
  /** The photo until the server has it. */
  file?: File
  upload?: 'busy' | 'failed'
}

export interface ReimbursementForm {
  title: string
  department_id: string | null
  lines: LineForm[]
}

let seq = 0
export function blankLine(over: Partial<LineForm> = {}): LineForm {
  seq += 1
  return { key: `r${seq}`, date: '', category_id: null, description: '', amount: '', attachment_id: null, file_name: '', content_type: '', no_receipt_reason: '', duplicate: null, ...over }
}

/** The form for a saved request. A copy leaves the receipts behind: they belong to the first request. */
export function toForm(r: Reimbursement, copy = false): ReimbursementForm {
  return {
    title: r.title,
    department_id: r.department_id,
    lines: r.lines.map((l) =>
      blankLine({
        date: (l.date ?? '').slice(0, 10),
        category_id: l.category_id,
        description: l.description,
        amount: (toCents(l.amount) ?? 0n) === 0n ? '' : l.amount,
        no_receipt_reason: l.no_receipt_reason,
        ...(copy ? {} : { attachment_id: l.attachment_id, file_name: l.file_name, content_type: l.content_type, duplicate: l.duplicate }),
      }),
    ),
  }
}

export interface ReimbursementInput {
  title: string
  department_id: string | null
  lines: Array<{ date: string; category_id: string | null; description: string; amount: string; attachment_id: string | null; no_receipt_reason: string }>
}

export function toInput(f: ReimbursementForm): ReimbursementInput {
  return {
    title: f.title.trim(),
    department_id: f.department_id,
    lines: f.lines.map((l) => ({
      date: l.date,
      category_id: l.category_id,
      description: l.description.trim(),
      amount: l.amount || '0',
      attachment_id: l.attachment_id,
      no_receipt_reason: l.attachment_id ? '' : l.no_receipt_reason.trim(),
    })),
  }
}

/** Nothing worth saving yet: opening the form must not leave an empty draft behind. */
export const isBlank = (f: ReimbursementForm): boolean =>
  f.title.trim() === '' && f.lines.every((l) => !l.attachment_id && !l.description.trim() && !l.amount && !l.no_receipt_reason.trim())

export const formTotal = (f: ReimbursementForm): string => sumAmounts(f.lines.map((l) => l.amount || '0'))

/** Whether a line without a receipt is over the amount that needs one. */
export const needsReceipt = (amount: string, over: string): boolean => (toCents(amount || '0') ?? 0n) > (toCents(over) ?? 0n)

/**
 * Makes a phone photo smaller before upload: 2000px is plenty to read a
 * receipt. Small files go as they are, so the same file sent twice is still
 * recognised. Returns the original when the browser can't read the image.
 */
export async function shrinkPhoto(file: File, maxBytes = 1_500_000, maxSide = 2000): Promise<File> {
  if (!file.type.startsWith('image/') || file.size <= maxBytes) return file
  try {
    const img = await createImageBitmap(file, { imageOrientation: 'from-image' })
    const scale = Math.min(1, maxSide / Math.max(img.width, img.height))
    const canvas = document.createElement('canvas')
    canvas.width = Math.round(img.width * scale)
    canvas.height = Math.round(img.height * scale)
    canvas.getContext('2d')!.drawImage(img, 0, 0, canvas.width, canvas.height)
    img.close()
    const blob = await new Promise<Blob | null>((ok) => canvas.toBlob(ok, 'image/jpeg', 0.85))
    if (!blob || blob.size >= file.size) return file
    return new File([blob], file.name.replace(/\.\w+$/, '') + '.jpg', { type: 'image/jpeg' })
  } catch {
    return file
  }
}

// ---- approval rules ----

/** Adds a limit before the open-ended last row, above the highest one. */
export function addTier(tiers: Tier[]): Tier[] {
  const last = tiers[tiers.length - 1] ?? { up_to: null, steps: ['owner'] as StepKind[] }
  return [...tiers.slice(0, -1), { up_to: '', steps: [...last.steps] }, last]
}

export function toggleStep(steps: StepKind[], k: StepKind): StepKind[] {
  return STEP_KINDS.filter((x) => (x === k ? !steps.includes(k) : steps.includes(x)))
}

const POSTABLE = new Set(['expense', 'other_expense', 'cogs', 'other_current_asset', 'fixed_asset', 'other_asset'])

/** Accounts a receipt may be posted to; the server checks the same list. */
export const postable = (a: { category: string }): boolean => POSTABLE.has(a.category)
