import { useEffect, useMemo, useRef, useState } from 'react'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, buttonClasses, cx, EmptyState, formatIDR, PageSpinner, Spinner } from '@notulen/ui'
import { DecideBar } from '../../../components/reimbursements/Decide'
import { Avatar, DuplicateNote, KeyBar, PurchaseTimeline, ReceiptStrip, ReceiptViewer, StatusBadge, Timeline } from '../../../components/reimbursements/Shared'
import { BudgetImpact } from '../../../components/budgets/Impact'
import { AfterApproval, OrderLink, PurchaseBody, PurchaseTotals } from '../../../components/purchaseRequests/Parts'
import { api, biz } from '../../../lib/api'
import { mergeQueue, purchaseTitle, requestPath, requestsChanged, useQueue, useRequest, type QueueItem, type RequestKind } from '../../../lib/approvals'
import { useKeys } from '../../../lib/keys'
import { useSave } from '../../../lib/mutation'
import type { PurchaseRequest } from '../../../lib/purchaseRequests'
import { ageOf, totalOf, type Reimbursement } from '../../../lib/reimbursements'

interface Search {
  id?: string
  view?: 'decided'
}

export const Route = createFileRoute('/b/$businessId/approvals')({
  validateSearch: (s: Record<string, unknown>): Search => ({ id: typeof s.id === 'string' ? s.id : undefined, view: s.view === 'decided' ? 'decided' : undefined }),
  component: Approvals,
})

/** Everything waiting for this member, next to the request being read. */
function Approvals() {
  const { businessId } = Route.useParams()
  const { id, view } = Route.useSearch()
  const t = useT()
  const navigate = useNavigate({ from: Route.fullPath })
  const decided = view === 'decided'
  const list = useQueue(businessId, decided)
  const rows = useMemo(() => mergeQueue(list.a ?? [], list.b ?? [], decided), [list.a, list.b, decided])
  // Larger screens open the first request; phones start with the list.
  const current = id ?? rows[0]?.id
  const request = useRequest(businessId, current, rows.find((x) => x.id === current)?.kind)
  const doc = request.doc
  const r = doc?.r
  const receipts = doc?.kind === 'reimbursement' && doc.r.receipts > 0 ? doc.r.lines : undefined
  const [viewing, setViewing] = useState<number | null>(null)
  const last = useRef<{ kind: RequestKind; id: string } | null>(null)
  const go = (next: string | undefined) => void navigate({ search: (s) => ({ ...s, id: next }), replace: Boolean(id) })
  const at = rows.findIndex((x) => x.id === current)
  const move = (d: number) => {
    const n = rows[Math.max(0, Math.min(rows.length - 1, at + d))]
    if (n && n.id !== current) go(n.id)
  }
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    box.current?.querySelector('[aria-current="true"]')?.scrollIntoView({ block: 'nearest' })
  }, [current])

  const undo = useSave({
    mutationFn: (x: { kind: RequestKind; id: string }, ctx) => api.post<{ id: string }>(biz(businessId, `${requestPath[x.kind]}/${x.id}/undo`), undefined, { idempotencyKey: ctx.idempotencyKey }),
    invalidate: () => requestsChanged(businessId),
    success: () => t('rmb.detail.undone'),
    onSuccess: (d) => {
      last.current = null
      void navigate({ search: { id: d.id } })
    },
  })
  const undoLast = () => {
    const target = doc?.r.can.undo ? { kind: doc.kind, id: doc.r.id } : last.current
    if (target && !undo.isPending) undo.mutate(target)
  }
  const onDecided = () => {
    if (doc) last.current = { kind: doc.kind, id: doc.r.id }
    if (decided) return
    const next = rows[at + 1] ?? rows[at - 1]
    // On phones an empty id is the list again.
    go(window.innerWidth < 768 ? undefined : next?.id)
  }
  useKeys({
    j: () => move(1),
    k: () => move(-1),
    arrowdown: () => move(1),
    arrowup: () => move(-1),
    z: undoLast,
    ' ': receipts ? () => setViewing(receipts.findIndex((l) => l.attachment_id)) : undefined,
  })

  if (list.isPending) return <PageSpinner />
  if (list.error) return <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
  return (
    <div className="flex h-full min-h-0 flex-1 flex-col">
      <div className="flex min-h-0 flex-1">
        <div ref={box} className={cx('min-h-0 w-full shrink-0 flex-col overflow-y-auto border-r border-border md:flex md:w-[320px] xl:w-[400px]', id ? 'hidden' : 'flex')}>
          <header className="flex flex-col gap-1 border-b border-border px-5 pt-6 pb-5">
            <h1 className="text-[20px] leading-6 font-semibold tracking-[-0.02em] text-ink">{decided ? t('approvals.decided.title') : rows.length ? t('approvals.count', { n: rows.length }) : t('nav.approvals')}</h1>
            {!decided && rows.length > 0 && <p className="text-[13px] text-ink-dim">{t('approvals.total', { amount: formatIDR(totalOf(rows)) })}</p>}
          </header>
          {list.partial && <p className="border-b border-border px-5 py-3 text-[13px] text-warning">{t('approvals.partial')}</p>}
          {rows.map((x) => (
            <QueueRow key={x.id} row={x} decided={decided} active={x.id === current} onClick={() => go(x.id)} />
          ))}
          {rows.length === 0 && <EmptyState title={t(decided ? 'approvals.decided.empty' : 'approvals.empty.title')} description={decided ? undefined : t('approvals.empty.body')} />}
          <button type="button" className="px-5 py-4 text-left text-[13px] text-ink-dim hover:text-ink hover:underline" onClick={() => void navigate({ search: decided ? {} : { view: 'decided' } })}>
            {t(decided ? 'approvals.back' : 'approvals.decided')}
          </button>
        </div>
        <div className={cx('min-h-0 min-w-0 flex-1 flex-col md:flex', id ? 'flex' : 'hidden')}>
          {id && (
            <button type="button" onClick={() => go(undefined)} className="flex h-11 shrink-0 items-center border-b border-border px-5 text-left text-[14px] text-ink-dim md:hidden">
              ← {t(decided ? 'approvals.decided.title' : 'nav.approvals')}
            </button>
          )}
          {!current ? null : request.error ? (
            <EmptyState title={t('error.not_found')} />
          ) : !doc || !r ? (
            <div className="flex flex-1 items-center justify-center">
              <Spinner />
            </div>
          ) : (
            <>
              {doc.kind === 'purchase' ? (
                <Purchase key={r.id} businessId={businessId} r={doc.r} onUndo={r.can.undo ? undoLast : undefined} />
              ) : (
                <Request key={r.id} businessId={businessId} r={doc.r} onOpen={setViewing} onUndo={r.can.undo ? undoLast : undefined} />
              )}
              <DecideBar key={`bar-${r.id}`} businessId={businessId} doc={doc} onDone={onDecided} />
              {receipts && <ReceiptViewer businessId={businessId} lines={receipts} index={viewing} onIndex={setViewing} onClose={() => setViewing(null)} />}
            </>
          )}
        </div>
      </div>
      <KeyBar
        keys={[
          ['J K', t('rmb.key.move')],
          ...(receipts ? ([[t('rmb.key.space'), t('rmb.key.zoom')]] as Array<[string, string]>) : []),
          ['A', t('rmb.key.approve')],
          ['R', t('rmb.key.return')],
          ['X', t('rmb.key.reject')],
          ['Z', t('rmb.key.undo')],
        ]}
      />
    </div>
  )
}

function QueueRow({ row, decided, active, onClick }: { row: QueueItem; decided: boolean; active: boolean; onClick: () => void }) {
  const t = useT()
  const age = ageOf(row.waiting_since)
  return (
    <button type="button" onClick={onClick} aria-current={active} className={cx('flex w-full gap-3 border-b border-l-2 border-b-border px-5 py-3.5 pl-[18px] text-left', active ? 'border-l-transparent md:border-l-ink md:bg-canvas' : 'border-l-transparent hover:bg-canvas')}>
      <Avatar name={row.user_name} />
      <span className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="flex items-baseline justify-between gap-3">
          <span className="truncate text-[14px] font-medium text-ink">{row.kind === 'purchase' ? purchaseTitle(row, t) : row.title}</span>
          <Amount value={row.total} className="text-[13px]" />
        </span>
        <span className="flex items-center justify-between gap-3 text-[13px] text-ink-dim">
          <span className="truncate">
            {row.user_name} · {row.number}
          </span>
          {decided ? <StatusBadge row={row} /> : <span className="shrink-0">{age.unit === 'now' ? t('approvals.age.now') : t(`approvals.age.${age.unit}`, { n: age.n })}</span>}
        </span>
        {!decided && row.over_budget && <span className="text-[12px] text-negative">{t('approvals.over')}</span>}
        {!decided && age.unit === 'days' && <span className="text-[12px] text-warning">{t('approvals.long')}</span>}
      </span>
    </button>
  )
}

function Request({ businessId, r, onOpen, onUndo }: { businessId: string; r: Reimbursement; onOpen: (i: number) => void; onUndo?: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-6 overflow-y-auto px-5 py-6 md:px-8">
      <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
        <div className="flex min-w-0 flex-col gap-1">
          <h2 className="text-[20px] leading-6 font-semibold tracking-[-0.02em] text-ink">{r.title}</h2>
          <p className="text-[13px] text-ink-dim">{[r.user_name, r.department_name, r.submitted_at && t('rmb.detail.meta.sent', { date: formatDate(r.submitted_at, locale, 'dateTime') })].filter(Boolean).join(' · ')}</p>
        </div>
        <div className="flex items-center gap-3">
          {!r.can.decide && <StatusBadge row={r} />}
          <Amount value={r.total} className="text-[20px] leading-6 font-semibold" />
        </div>
      </div>
      <ReceiptStrip businessId={businessId} lines={r.lines} onOpen={onOpen} />
      <div className="flex flex-col">
        {r.lines.map((l) => (
          <div key={l.id} className="flex flex-col gap-1 border-b border-border py-2.5">
            <div className="flex flex-wrap items-baseline gap-x-4 gap-y-0.5">
              <p className="min-w-0 flex-1 text-[14px] text-ink">{l.description}</p>
              <p className="text-[13px] text-ink-dim max-md:order-last md:w-24">{formatDate(l.date, locale, 'short')}</p>
              <p className="text-[13px] text-ink-dim max-md:order-last max-md:flex-1 md:w-40">{l.category_name}</p>
              <Amount value={l.amount} symbol={false} className="w-24 text-right text-[13px] font-medium" />
            </div>
            {l.no_receipt_reason && <p className="text-[12px] text-warning">{t('rmb.detail.noReceipt', { reason: l.no_receipt_reason })}</p>}
            <DuplicateNote businessId={businessId} duplicate={l.duplicate} />
          </div>
        ))}
      </div>
      <div className="grid grid-cols-1 gap-8 xl:grid-cols-2">
        <section className="flex flex-col gap-3.5">
          <h3 className="text-[14px] font-semibold text-ink">{t('rmb.detail.history')}</h3>
          <Timeline businessId={businessId} r={r} />
        </section>
        <BudgetImpact r={r} />
      </div>
      {onUndo && <Button className="self-start" size="sm" variant="secondary" label={t('rmb.detail.undo')} shortcut="Z" onClick={onUndo} />}
    </div>
  )
}

function Purchase({ businessId, r, onUndo }: { businessId: string; r: PurchaseRequest; onUndo?: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-6 overflow-y-auto px-5 py-6 md:px-8">
      <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
        <div className="flex min-w-0 flex-col gap-1">
          <h2 className="text-[20px] leading-6 font-semibold tracking-[-0.02em] text-ink">{purchaseTitle(r, t)}</h2>
          <p className="text-[13px] text-ink-dim">{[r.number, r.submitted_at && t('rmb.detail.meta.sent', { date: formatDate(r.submitted_at, locale, 'dateTime') })].filter(Boolean).join(' · ')}</p>
        </div>
        <div className="flex items-center gap-3">
          {!r.can.decide && <StatusBadge row={r} />}
          <Amount value={r.total} className="text-[20px] leading-6 font-semibold" />
        </div>
      </div>
      <PurchaseBody businessId={businessId} r={r} />
      <div className="grid grid-cols-1 items-start gap-8 xl:grid-cols-2">
        <section className="flex flex-col gap-3.5">
          <h3 className="text-[14px] font-semibold text-ink">{t('rmb.detail.history')}</h3>
          <PurchaseTimeline r={r} />
        </section>
        <div className="flex min-w-0 flex-col gap-6">
          <PurchaseTotals v={r} ppnOnly />
          <BudgetImpact r={r} />
        </div>
      </div>
      <AfterApproval r={r} />
      <div className="flex gap-2">
        {onUndo && <Button size="sm" variant="secondary" label={t('rmb.detail.undo')} shortcut="Z" onClick={onUndo} />}
        <OrderLink businessId={businessId} r={r} className={buttonClasses({ size: 'sm', variant: 'secondary' })} />
      </div>
    </div>
  )
}
