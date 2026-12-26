import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { formatDate, useLocale, useT, type TFunction } from '@notulen/i18n'
import { Badge, Button, cx, Dialog, Kbd, Spinner } from '@notulen/ui'
import type { PurchaseRequest } from '../../lib/purchaseRequests'
import { useMe } from '../../lib/queries'
import { firstName, isPdf, maskedAccount, useReceiptUrl, type PlannedStep, type Reimbursement, type ReimbursementLine, type ReimbursementRow } from '../../lib/reimbursements'
import { openAttachment } from '../expenses/ExpenseFields'

/** The shortcuts of a page, in a bar at the bottom. Hidden on phones. */
export function KeyBar({ keys }: { keys: Array<[string, string]> }) {
  return (
    <div className="sticky bottom-0 mt-auto hidden h-11 shrink-0 items-center gap-5 border-t border-border bg-surface px-8 md:flex">
      {keys.map(([k, label]) => (
        <Kbd key={k} keyLabel={k} label={label} />
      ))}
    </div>
  )
}

export function Avatar({ name }: { name: string }) {
  const text = name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((p) => p[0]!.toUpperCase())
    .join('')
  return <div className="flex size-7 shrink-0 items-center justify-center rounded-full bg-raised text-[11px] font-semibold text-ink-dim">{text}</div>
}

/** "Sari", "Sari atau Dimas", "Sari dan 2 orang lain". */
export function someone(names: string[], t: TFunction): string {
  if (names.length === 0) return t('rmb.step.nobody')
  if (names.length === 1) return names[0]!
  if (names.length === 2) return t('rmb.or', { a: names[0]!, b: names[1]! })
  return t('rmb.orMore', { a: names[0]!, n: names.length - 1 })
}

export function StatusBadge({ row }: { row: Pick<ReimbursementRow, 'status' | 'approvers'> & { paid_on?: string | null } }) {
  const t = useT()
  const { locale } = useLocale()
  switch (row.status) {
    case 'waiting':
      return <Badge tone="ink">{row.approvers.length === 1 ? t('rmb.status.waitingFor', { name: firstName(row.approvers[0]!) }) : t('rmb.status.waiting')}</Badge>
    case 'returned':
      return <Badge tone="warning">{t('rmb.status.returned')}</Badge>
    case 'rejected':
      return <Badge tone="negative">{t('rmb.status.rejected')}</Badge>
    case 'approved':
      return <Badge status="claimed">{t('rmb.status.approved')}</Badge>
    case 'paid':
      return <Badge tone="positive">{row.paid_on ? t('rmb.status.paidOn', { date: formatDate(row.paid_on, locale, 'short') }) : t('rmb.status.paid')}</Badge>
    default:
      return <Badge tone="neutral">{t('rmb.status.draft')}</Badge>
  }
}

type Dot = 'done' | 'now' | 'next' | 'bad'

function TimelineItem({ dot, title, detail, note, last }: { dot: Dot; title: ReactNode; detail?: ReactNode; note?: string; last: boolean }) {
  return (
    <li className="flex gap-3">
      <div className="flex flex-col items-center">
        <span
          className={cx(
            'flex size-5 shrink-0 items-center justify-center rounded-full border',
            dot === 'done' ? 'border-positive bg-positive' : dot === 'bad' ? 'border-negative bg-negative' : dot === 'now' ? 'border-ink' : 'border-border-strong',
          )}
        >
          {dot === 'now' && <span className="size-1.5 rounded-full bg-ink" />}
          {(dot === 'done' || dot === 'bad') && (
            <svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden>
              <path d={dot === 'done' ? 'M2.5 6.2l2.3 2.3 4.7-5' : 'M3.2 3.2l5.6 5.6M8.8 3.2L3.2 8.8'} stroke="#FFFFFF" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          )}
        </span>
        {!last && <span className="my-1 min-h-3 w-px flex-1 bg-border-strong" />}
      </div>
      <div className={cx('flex min-w-0 flex-1 flex-col gap-0.5', !last && 'pb-3.5')}>
        <p className={cx('text-[13px] leading-5 font-medium', dot === 'next' ? 'text-ink-dim' : 'text-ink')}>{title}</p>
        {detail && <p className="text-[12px] leading-4 text-ink-dim">{detail}</p>}
        {note && <p className="mt-1.5 rounded-[8px] bg-canvas px-2.5 py-2 text-[13px] leading-[18px] break-words whitespace-pre-line text-ink">{note}</p>}
      </div>
    </li>
  )
}

interface Item {
  key: string
  dot: Dot
  title: string
  detail?: ReactNode
  note?: string
}

type Decided = Pick<Reimbursement, 'user_id' | 'user_name' | 'submitted_at' | 'can_decide' | 'steps'>

/** Sent, then one entry for each approval step. */
function useStepItems(r: Decided): Item[] {
  const t = useT()
  const { locale } = useLocale()
  const me = useMe().data?.user.id
  const at = (d: string | null) => formatDate(d, locale, 'dateTime')
  const you = (id: string | null, name: string) => (id && id === me ? capital(t('rmb.you')) : name)
  const items: Item[] = []
  if (r.submitted_at) items.push({ key: 'sent', dot: 'done', title: t('rmb.step.sent', { name: you(r.user_id, r.user_name) }), detail: at(r.submitted_at) })
  for (const s of r.steps) {
    if (s.status === 'cancelled') continue
    const kind = t(`rmb.kind.${s.kind}`)
    if (s.status === 'waiting' || s.status === 'pending') {
      const name = s.status === 'waiting' ? (r.can_decide ? capital(t('rmb.you')) : someone(s.approvers, t)) : kind
      items.push({ key: s.id, dot: s.status === 'waiting' ? 'now' : 'next', title: t('rmb.step.waiting', { name }), detail: s.status === 'waiting' ? `${kind} · ${t('rmb.step.now')}` : undefined })
    } else {
      items.push({ key: s.id, dot: s.status === 'approved' ? 'done' : 'bad', title: t(`rmb.step.${s.status}`, { name: you(s.decided_by, s.decided_by_name) }), detail: `${kind} · ${at(s.decided_at)}`, note: s.note })
    }
  }
  return items
}

/** What happened to a purchase request and what comes next. */
export function PurchaseTimeline({ r }: { r: PurchaseRequest }) {
  const t = useT()
  const { locale } = useLocale()
  const items = useStepItems(r)
  if (r.status === 'waiting') items.push({ key: 'order', dot: 'next', title: t('prq.step.order') })
  if (r.status === 'approved') {
    const voided = r.order?.status === 'void'
    items.push({ key: 'order', dot: voided ? 'bad' : 'done', title: t(voided ? 'prq.step.orderVoid' : 'prq.step.order'), detail: formatDate(r.approved_on, locale) })
  }
  return <Items items={items} />
}

/** What happened to a reimbursement and what comes next. */
export function Timeline({ businessId, r }: { businessId: string; r: Reimbursement }) {
  const t = useT()
  const { locale } = useLocale()
  const me = useMe().data?.user.id
  const items = useStepItems(r)
  if (r.approved_on) items.push({ key: 'posted', dot: 'done', title: t('rmb.step.posted'), detail: `${t('rmb.step.posted.auto')} · ${formatDate(r.approved_on, locale)}` })
  if (r.payment) {
    const to = maskedAccount(r.payment.payout_bank, r.payment.payout_account)
    items.push({ key: 'paid', dot: 'done', title: t('rmb.step.paid'), detail: [formatDate(r.payment.date, locale), to && t('rmb.step.to', { account: to })].filter(Boolean).join(' · ') })
  } else if (r.status === 'waiting' || r.status === 'approved') {
    items.push({ key: 'pay', dot: r.status === 'approved' ? 'now' : 'next', title: t('rmb.step.pay'), detail: r.user_id === me ? <PayoutHint businessId={businessId} bank={r.payout.bank} account={r.payout.account} /> : undefined })
  }
  return <Items items={items} />
}

/** The approvers a request would get, before it is sent. `last` is what happens once they agree. */
export function PlanTimeline({ steps, last }: { steps: PlannedStep[]; last: { title: string; detail?: ReactNode } }) {
  const t = useT()
  if (steps.length === 0) return <p className="text-[13px] leading-[18px] text-ink-dim">{t('rmb.edit.auto')}</p>
  return <Items items={[...steps.map((s) => ({ key: s.kind, dot: 'next' as const, title: t('rmb.step.waiting', { name: someone(s.approvers, t) }), detail: t(`rmb.kind.${s.kind}`) })), { key: 'last', dot: 'next' as const, ...last }]} />
}

function Items({ items }: { items: Item[] }) {
  return (
    <ol className="flex flex-col font-sans">
      {items.map(({ key, ...it }, i) => (
        <TimelineItem key={key} {...it} last={i === items.length - 1} />
      ))}
    </ol>
  )
}

export function PayoutHint({ businessId, bank, account }: { businessId: string; bank: string; account: string }) {
  const t = useT()
  const to = maskedAccount(bank, account)
  if (to) return t('rmb.step.to', { account: to })
  return (
    <>
      {t('rmb.step.noAccount')} ·{' '}
      <Link to="/b/$businessId/settings/me" params={{ businessId }} className="font-medium text-ink underline underline-offset-2">
        {t('rmb.step.addAccount')}
      </Link>
    </>
  )
}

const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

export type ReceiptFile = Pick<ReimbursementLine, 'attachment_id' | 'file_name' | 'content_type'>

/** A receipt photo, or a tile for PDFs and files the browser can't show. */
export function ReceiptImage({ businessId, file, local, className, fit = 'cover' }: { businessId: string; file: ReceiptFile; local?: string; className?: string; fit?: 'cover' | 'contain' }) {
  const t = useT()
  const pdf = isPdf(file.content_type, file.file_name)
  const url = useReceiptUrl(businessId, pdf || local ? null : file.attachment_id)
  const [broken, setBroken] = useState<string | null>(null)
  const src = local ?? url.data
  if (!pdf && src && broken !== src)
    return <img src={src} alt={file.file_name} loading="lazy" onError={() => setBroken(src)} className={cx(fit === 'cover' ? 'object-cover object-top' : 'object-contain', className)} />
  return (
    <div className={cx('flex flex-col items-center justify-center gap-1 overflow-hidden bg-surface p-1 text-center font-sans text-ink-dim', className)}>
      {!pdf && url.isPending && file.attachment_id ? <Spinner size={14} /> : <span className="max-w-full truncate font-mono text-[11px]">{pdf ? 'PDF' : fit === 'contain' ? t('rmb.detail.noFile') : '?'}</span>}
    </div>
  )
}

/** The receipts of a request side by side; click or Space enlarges one. */
export function ReceiptStrip({ businessId, lines, onOpen, small }: { businessId: string; lines: ReimbursementLine[]; onOpen: (i: number) => void; small?: boolean }) {
  const files = lines.map((l, i) => ({ l, i })).filter((x) => x.l.attachment_id)
  if (files.length === 0) return null
  return (
    <div className="flex gap-4 overflow-x-auto rounded-[12px] bg-raised p-4 md:p-5">
      {files.map(({ l, i }) => (
        <button key={l.id} type="button" onClick={() => onOpen(i)} aria-label={l.description || l.file_name} className="shrink-0 rounded-[4px] shadow-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink">
          <ReceiptImage businessId={businessId} file={l} className={small ? 'h-[88px] w-[66px] rounded-[4px]' : 'h-[160px] w-[128px] rounded-[4px] md:w-[150px]'} />
        </button>
      ))}
    </div>
  )
}

/** One receipt, large, with the next and previous ones on the arrow keys. */
export function ReceiptViewer({ businessId, lines, index, onIndex, onClose }: { businessId: string; lines: ReimbursementLine[]; index: number | null; onIndex: (i: number) => void; onClose: () => void }) {
  const t = useT()
  const files = lines.map((l, i) => ({ l, i })).filter((x) => x.l.attachment_id)
  const at = files.findIndex((x) => x.i === index)
  const cur = files[at]
  if (!cur) return null
  const move = (d: number) => {
    const n = files[at + d]
    if (n) onIndex(n.i)
  }
  return (
    <Dialog
      open
      onClose={onClose}
      size="lg"
      title={cur.l.description || cur.l.file_name}
      description={t('rmb.edit.lineOf', { i: at + 1, n: files.length })}
      footer={<Button variant="secondary" label={t('rmb.detail.openFile')} onClick={() => void openAttachment(businessId, cur.l.attachment_id!)} />}
    >
      <div
        tabIndex={0}
        data-autofocus
        className="outline-none"
        onKeyDown={(e) => {
          if (e.key === 'ArrowRight' || e.key === 'j') move(1)
          else if (e.key === 'ArrowLeft' || e.key === 'k') move(-1)
          else if (e.key === ' ') onClose()
          else return
          e.preventDefault()
        }}
      >
        <ReceiptImage key={cur.l.attachment_id} businessId={businessId} file={cur.l} fit="contain" className="mx-auto max-h-[60vh] min-h-40 w-full rounded-[8px] bg-raised" />
      </div>
    </Dialog>
  )
}

/** Warns that the same file is on another request. */
export function DuplicateNote({ businessId, duplicate }: { businessId: string; duplicate: ReimbursementLine['duplicate'] }) {
  const t = useT()
  if (!duplicate) return null
  return (
    <p className="text-[12px] leading-4 text-warning">
      {duplicate.number ? t('rmb.duplicate', { number: duplicate.number }) : t('rmb.duplicate.draft')}{' '}
      {duplicate.id && (
        <Link to="/b/$businessId/reimbursements/$reimbursementId" params={{ businessId, reimbursementId: duplicate.id }} className="font-medium underline underline-offset-2">
          {t('rmb.duplicate.see', { number: duplicate.number || t('rmb.status.draft') })}
        </Link>
      )}
    </p>
  )
}
