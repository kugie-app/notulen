import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Breadcrumb, Button, buttonClasses, Card, EmptyState, PageSpinner, TopBar } from '@notulen/ui'
import { BudgetImpact, BudgetNote } from '../../../../components/budgets/Impact'
import { AfterApproval, OrderLink, PurchaseBody, PurchaseTotals } from '../../../../components/purchaseRequests/Parts'
import { DecideBar } from '../../../../components/reimbursements/Decide'
import { PurchaseTimeline, someone, StatusBadge } from '../../../../components/reimbursements/Shared'
import { api, biz } from '../../../../lib/api'
import { purchaseTitle, requestsChanged } from '../../../../lib/approvals'
import { useSave } from '../../../../lib/mutation'
import { usePurchaseRequest, type PurchaseRequest } from '../../../../lib/purchaseRequests'
import { useMe } from '../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchase-requests/$requestId')({
  validateSearch: (s: Record<string, unknown>): { sent?: boolean } => ({ sent: s.sent === true || undefined }),
  component: Detail,
})

function Detail() {
  const { businessId, requestId } = Route.useParams()
  const { sent } = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const me = useMe().data?.user.id
  const q = usePurchaseRequest(businessId, requestId)
  const r = q.data
  const change = useSave({
    mutationFn: (path: 'withdraw' | 'undo', ctx) => api.post<PurchaseRequest>(biz(businessId, `/purchase-requests/${requestId}/${path}`), undefined, { idempotencyKey: ctx.idempotencyKey }),
    invalidate: () => requestsChanged(businessId),
    success: (_d, path) => t(path === 'withdraw' ? 'rmb.detail.withdrawn' : 'rmb.detail.undone'),
    onSuccess: (_d, path) => {
      if (path === 'withdraw') void navigate({ to: '/b/$businessId/purchase-requests/edit', params: { businessId }, search: { id: requestId } })
    },
  })
  const list = (
    <Link key="list" to="/b/$businessId/purchase-requests" params={{ businessId }} className="hover:text-ink">
      <span className="max-md:sr-only">{t('nav.purchaseRequests')}</span>
      <span aria-hidden className="md:hidden">
        ←
      </span>
    </Link>
  )
  if (q.error) return <EmptyState title={t('error.not_found')} action={list} />
  if (!r) return <PageSpinner />
  const round = Math.max(0, ...r.steps.map((s) => s.round))
  const steps = r.steps.filter((s) => s.round === round && s.status !== 'cancelled')
  const withdraw = r.can.withdraw && <Button size="sm" variant={sent ? 'ghost' : 'secondary'} loading={change.isPending} label={t('rmb.detail.withdraw')} onClick={() => change.mutate('withdraw')} />
  return (
    <div className="flex min-h-full flex-1 flex-col">
      <TopBar
        className="max-md:px-5"
        title={
          <>
            <Breadcrumb
              items={[
                list,
                <span key="number" className="font-mono text-[13px]">
                  {r.number || t('rmb.status.draft')}
                </span>,
              ]}
            />
            <StatusBadge row={r} />
          </>
        }
        actions={
          <div className="flex items-center gap-2">
            {r.can.undo && <Button size="sm" variant="ghost" loading={change.isPending} label={t(r.status === 'approved' ? 'rmb.detail.undoApproval' : 'rmb.detail.undo')} onClick={() => change.mutate('undo')} />}
            {!sent && <span className="max-md:hidden">{withdraw}</span>}
            {r.can.edit && (
              <Link to="/b/$businessId/purchase-requests/edit" params={{ businessId }} search={{ id: r.id }} className={buttonClasses({ size: 'sm' })}>
                {t(r.status === 'returned' ? 'rmb.detail.fix' : 'common.edit')}
              </Link>
            )}
            {r.user_id === me && r.status === 'rejected' && (
              <Link to="/b/$businessId/purchase-requests/edit" params={{ businessId }} search={{ copy: r.id }} className={buttonClasses({ size: 'sm', variant: 'secondary' })}>
                {t('rmb.detail.copy')}
              </Link>
            )}
            <OrderLink businessId={businessId} r={r} className={buttonClasses({ size: 'sm' })} />
          </div>
        }
      />
      <div className="grid flex-1 grid-cols-1 content-start items-start gap-8 px-5 py-6 md:px-8 md:py-7 xl:grid-cols-[minmax(0,1fr)_340px]">
        <div className="flex min-w-0 flex-col gap-7">
          {sent && (
            <div className="flex flex-col gap-1 rounded-[12px] bg-canvas p-5">
              <p className="text-[18px] font-semibold text-ink">{r.status === 'waiting' ? t('rmb.detail.sentTitle', { name: someone(r.approvers, t) }) : t(`rmb.status.${r.status}`)}</p>
              <p className="text-[13px] text-ink-dim">{r.status === 'waiting' ? t('prq.detail.sentBody') : t('prq.step.order')}</p>
              <div className="mt-3 flex flex-wrap gap-2">
                <Link to="/b/$businessId/purchase-requests" params={{ businessId }} className={buttonClasses({ size: 'sm' })}>
                  {t('rmb.detail.done')}
                </Link>
                {withdraw}
              </div>
            </div>
          )}
          <div className="flex items-start justify-between gap-4">
            <div className="flex min-w-0 flex-col gap-1">
              <h1 className="text-[22px] leading-7 font-semibold tracking-[-0.02em] text-ink">{purchaseTitle(r, t)}</h1>
              {r.submitted_at && <p className="text-[13px] text-ink-dim">{t('rmb.detail.meta.sent', { date: formatDate(r.submitted_at, locale, 'dateTime') })}</p>}
            </div>
            <Amount value={r.total} className="text-[20px] leading-7 font-semibold md:text-[22px]" />
          </div>
          {r.note && (
            <div className="flex flex-col gap-1 rounded-[10px] border border-warning/40 bg-warning-tint px-4 py-3 text-[13px]">
              <p className="font-medium text-ink">{t(r.status === 'returned' ? 'rmb.step.returned' : 'rmb.step.rejected', { name: r.note_by })}</p>
              <p className="whitespace-pre-line text-ink">{r.note}</p>
            </div>
          )}
          <PurchaseBody businessId={businessId} r={r} />
          <AfterApproval r={r} />
        </div>
        <aside className="flex min-w-0 flex-col gap-4">
          <PurchaseTotals v={r} ppnOnly />
          <Card padded title={r.status === 'waiting' && steps.length > 1 ? t('prq.detail.approvedCount', { n: steps.filter((s) => s.status === 'approved').length, total: steps.length }) : t('rmb.detail.history')}>
            <PurchaseTimeline r={r} />
            {r.budget.length > 0 && r.budget[0]!.budget === undefined && <BudgetNote budget={r.budget} />}
          </Card>
          <BudgetImpact r={r} boxed />
        </aside>
      </div>
      <DecideBar businessId={businessId} doc={{ kind: 'purchase', r }} className="sticky bottom-0" />
    </div>
  )
}
