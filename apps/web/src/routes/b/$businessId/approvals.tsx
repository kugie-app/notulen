import { useEffect, useMemo, useRef, useState } from 'react'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, cx, EmptyState, formatIDR, PageSpinner, Spinner } from '@notulen/ui'
import { DecideBar } from '../../../components/reimbursements/Decide'
import { Avatar, DuplicateNote, KeyBar, ReceiptStrip, ReceiptViewer, StatusBadge, Timeline } from '../../../components/reimbursements/Shared'
import { api, biz } from '../../../lib/api'
import { useKeys } from '../../../lib/keys'
import { useSave } from '../../../lib/mutation'
import { ageOf, rmbChanged, totalOf, useReimbursement, useReimbursements, type Reimbursement, type ReimbursementRow } from '../../../lib/reimbursements'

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
  const list = useReimbursements(businessId, decided ? 'decided' : 'approvals')
  const rows = useMemo(() => {
    const all = [...(list.data ?? [])]
    return decided ? all : all.sort((a, b) => (a.waiting_since ?? '').localeCompare(b.waiting_since ?? ''))
  }, [list.data, decided])
  // Larger screens open the first request; phones start with the list.
  const current = id ?? rows[0]?.id
  const doc = useReimbursement(businessId, current)
  const r = doc.data
  const [viewing, setViewing] = useState<number | null>(null)
  const last = useRef<string | null>(null)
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
    mutationFn: (docId: string, ctx) => api.post<Reimbursement>(biz(businessId, `/reimbursements/${docId}/undo`), undefined, { idempotencyKey: ctx.idempotencyKey }),
    invalidate: () => rmbChanged(businessId),
    success: () => t('rmb.detail.undone'),
    onSuccess: (d) => {
      last.current = null
      void navigate({ search: { id: d.id } })
    },
  })
  const undoLast = () => {
    const target = r?.can.undo ? r.id : last.current
    if (target && !undo.isPending) undo.mutate(target)
  }
  const onDecided = (d: Reimbursement) => {
    last.current = d.id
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
    ' ': r?.receipts ? () => setViewing(r.lines.findIndex((l) => l.attachment_id)) : undefined,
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
          {!current ? null : doc.error ? (
            <EmptyState title={t('error.not_found')} />
          ) : !r ? (
            <div className="flex flex-1 items-center justify-center">
              <Spinner />
            </div>
          ) : (
            <>
              <Request key={r.id} businessId={businessId} r={r} onOpen={setViewing} onUndo={r.can.undo ? undoLast : undefined} />
              <DecideBar key={`bar-${r.id}`} businessId={businessId} r={r} onDone={onDecided} />
              <ReceiptViewer businessId={businessId} lines={r.lines} index={viewing} onIndex={setViewing} onClose={() => setViewing(null)} />
            </>
          )}
        </div>
      </div>
      <KeyBar
        keys={[
          ['J K', t('rmb.key.move')],
          [t('rmb.key.space'), t('rmb.key.zoom')],
          ['A', t('rmb.key.approve')],
          ['R', t('rmb.key.return')],
          ['X', t('rmb.key.reject')],
          ['Z', t('rmb.key.undo')],
        ]}
      />
    </div>
  )
}

function QueueRow({ row, decided, active, onClick }: { row: ReimbursementRow; decided: boolean; active: boolean; onClick: () => void }) {
  const t = useT()
  const age = ageOf(row.waiting_since)
  return (
    <button type="button" onClick={onClick} aria-current={active} className={cx('flex w-full gap-3 border-b border-l-2 border-b-border px-5 py-3.5 pl-[18px] text-left', active ? 'border-l-transparent md:border-l-ink md:bg-canvas' : 'border-l-transparent hover:bg-canvas')}>
      <Avatar name={row.user_name} />
      <span className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="flex items-baseline justify-between gap-3">
          <span className="truncate text-[14px] font-medium text-ink">{row.title}</span>
          <Amount value={row.total} className="text-[13px]" />
        </span>
        <span className="flex items-center justify-between gap-3 text-[13px] text-ink-dim">
          <span className="truncate">
            {row.user_name} · {row.number}
          </span>
          {decided ? <StatusBadge row={row} /> : <span className="shrink-0">{age.unit === 'now' ? t('approvals.age.now') : t(`approvals.age.${age.unit}`, { n: age.n })}</span>}
        </span>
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
      <section className="flex max-w-[420px] flex-col gap-3.5">
        <h3 className="text-[14px] font-semibold text-ink">{t('rmb.detail.history')}</h3>
        <Timeline businessId={businessId} r={r} />
      </section>
      {onUndo && <Button className="self-start" size="sm" variant="secondary" label={t('rmb.detail.undo')} shortcut="Z" onClick={onUndo} />}
    </div>
  )
}
