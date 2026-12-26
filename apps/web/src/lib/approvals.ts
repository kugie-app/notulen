import type { TFunction } from '@notulen/i18n'
import { prqKeys, usePurchaseRequest, usePurchaseRequests, type PurchaseRequest, type PurchaseRequestRow } from './purchaseRequests'
import { rmbChanged, useReimbursement, useReimbursements, type Reimbursement, type ReimbursementRow } from './reimbursements'

// The approval queue mixes reimbursements and purchase requests (PRO-2026).

export type RequestKind = 'reimbursement' | 'purchase'
export type QueueItem = ({ kind: 'reimbursement' } & ReimbursementRow) | ({ kind: 'purchase' } & PurchaseRequestRow)
export type RequestDoc = { kind: 'reimbursement'; r: Reimbursement } | { kind: 'purchase'; r: PurchaseRequest }

export const requestPath: Record<RequestKind, string> = { reimbursement: '/reimbursements', purchase: '/purchase-requests' }

/** Everything a decision on either kind can change. */
export const requestsChanged = (id: string) => [...rmbChanged(id), prqKeys.all(id), ['biz', id, 'budgets'], ['biz', id, 'purchases'], ['biz', id, 'contacts']]

/** One list from both: the longest waiting first, or the latest decided first. */
export function mergeQueue(reimbursements: ReimbursementRow[], purchases: PurchaseRequestRow[], decided: boolean): QueueItem[] {
  const all: QueueItem[] = [...reimbursements.map((r) => ({ kind: 'reimbursement' as const, ...r })), ...purchases.map((r) => ({ kind: 'purchase' as const, ...r }))]
  return decided ? all.sort((a, b) => (b.submitted_at ?? '').localeCompare(a.submitted_at ?? '')) : all.sort((a, b) => (a.waiting_since ?? '').localeCompare(b.waiting_since ?? ''))
}

/** Both lists. When only one fails the other still shows, with `partial` set. */
export function useQueue(businessId: string, decided: boolean) {
  const scope = decided ? 'decided' : 'approvals'
  const a = useReimbursements(businessId, scope)
  const b = usePurchaseRequests(businessId, scope)
  return { a: a.data, b: b.data, isPending: a.isPending || b.isPending, error: a.error && b.error, partial: Boolean(a.error || b.error) }
}

/** A request whose kind may be unknown: links in emails only carry its id. */
export function useRequest(businessId: string, id: string | undefined, kind: RequestKind | undefined): { doc?: RequestDoc; error: boolean } {
  const a = useReimbursement(businessId, kind === 'purchase' ? undefined : id)
  const b = usePurchaseRequest(businessId, kind === 'reimbursement' ? undefined : id)
  if (kind !== 'purchase' && a.data) return { doc: { kind: 'reimbursement', r: a.data }, error: false }
  if (kind !== 'reimbursement' && b.data) return { doc: { kind: 'purchase', r: b.data }, error: false }
  return { error: Boolean((kind === 'purchase' || a.error) && (kind === 'reimbursement' || b.error)) }
}

/** "Mesin seal", "Mesin seal dan 2 lainnya". */
export function purchaseTitle(r: Pick<PurchaseRequestRow, 'title' | 'line_count'>, t: TFunction): string {
  if (!r.title) return t('prq.noTitle')
  return r.line_count > 1 ? t('prq.titleMore', { title: r.title, n: r.line_count - 1 }) : r.title
}
