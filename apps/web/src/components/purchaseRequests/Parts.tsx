import { Link } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, formatIDR, TotalRow, toCents } from '@notulen/ui'
import type { PurchaseRequest, PurchaseRequestPreview } from '../../lib/purchaseRequests'
import { formatQty } from '../../lib/qty'
import { openAttachment } from '../expenses/ExpenseFields'
import { someone } from '../reimbursements/Shared'

/** Subtotal, PPN and total. `ppnOnly` leaves it out when it would only repeat the total. */
export function PurchaseTotals({ v, ppnOnly }: { ppnOnly?: boolean; v: Pick<PurchaseRequestPreview, 'subtotal' | 'dpp' | 'ppn_total' | 'total'> }) {
  const t = useT()
  const ppn = (toCents(v.ppn_total) ?? 0n) !== 0n
  if (ppnOnly && !ppn) return null
  return (
    <div className="flex flex-col gap-2.5 rounded-[12px] bg-canvas p-5">
      {ppn && (
        <>
          <TotalRow label={t('prq.tot.subtotal')} value={formatIDR(v.subtotal)} />
          <TotalRow label={t('prq.tot.dpp')} hint="11/12" value={formatIDR(v.dpp)} />
          <TotalRow label={t('prq.tot.ppn')} value={formatIDR(v.ppn_total)} />
        </>
      )}
      <TotalRow emphasis={ppn} className={ppn ? undefined : 'text-[14px]'} label={t('prq.tot.total')} value={formatIDR(v.total)} />
    </div>
  )
}

/** What is asked for, why, and the attached quotations. */
export function PurchaseBody({ businessId, r }: { businessId: string; r: PurchaseRequest }) {
  const t = useT()
  const { locale } = useLocale()
  const facts: Array<[string, string]> = [
    [t('prq.detail.by'), [r.user_name, r.department_name].filter(Boolean).join(' · ')],
    [t('prq.col.supplier'), r.supplier_name || '–'],
    [t('prq.edit.neededBy'), formatDate(r.needed_by, locale)],
  ]
  return (
    <div className="flex min-w-0 flex-col gap-6">
      {r.reason && (
        <section className="flex flex-col gap-1">
          <h2 className="text-[12px] text-ink-dim">{t('prq.detail.why')}</h2>
          <p className="text-[15px] leading-[22px] break-words whitespace-pre-line text-ink">{r.reason}</p>
        </section>
      )}
      <dl className="flex flex-wrap gap-x-10 gap-y-3">
        {facts.map(([k, v]) => (
          <div key={k} className="flex min-w-0 flex-col gap-0.5">
            <dt className="text-[12px] text-ink-dim">{k}</dt>
            <dd className="text-[14px] break-words text-ink">{v}</dd>
          </div>
        ))}
      </dl>
      <div className="flex flex-col overflow-hidden rounded-[10px] border border-border">
        {r.lines.map((l) => (
          <div key={l.id} className="flex items-start gap-4 border-b border-border px-4 py-3 last:border-b-0">
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              <p className="text-[14px] break-words text-ink">{l.description || '–'}</p>
              <p className="text-[13px] text-ink-dim">{l.account || l.category_name}</p>
            </div>
            <div className="flex shrink-0 flex-col items-end gap-0.5">
              <Amount value={l.amount} symbol={false} className="text-[13px] font-medium" />
              <p className="font-mono text-[12px] text-ink-dim">
                {formatQty(l.qty, locale)} {l.unit_name} × {formatIDR(l.unit_price, { symbol: false })}
              </p>
            </div>
          </div>
        ))}
      </div>
      {r.files.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {r.files.map((f) => (
            <button key={f.id} type="button" onClick={() => void openAttachment(businessId, f.id)} className="flex h-9 max-w-full items-center gap-2 rounded-[8px] border border-border px-3 text-[13px] text-ink hover:bg-canvas">
              <FileIcon />
              <span className="truncate">{f.file_name}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

/** Tells the approver what their decision does. */
export function AfterApproval({ r }: { r: PurchaseRequest }) {
  const t = useT()
  if (!r.can.decide) return null
  const next = r.steps.find((s) => s.status === 'pending')
  return (
    <div className="flex flex-col gap-1 rounded-[10px] bg-canvas px-4 py-3.5 text-[13px] leading-5">
      <p className="font-medium text-ink">{t('prq.after.title')}</p>
      <p className="text-ink-dim">{next ? t('prq.after.next', { name: next.approvers.length ? someone(next.approvers, t) : t(`rmb.kind.${next.kind}`) }) : t('prq.after.last', { supplier: r.supplier_name })}</p>
    </div>
  )
}

export function OrderLink({ businessId, r, className }: { businessId: string; r: PurchaseRequest; className: string }) {
  const t = useT()
  if (!r.order?.id) return null
  return (
    <Link to="/b/$businessId/purchases/orders/$orderId" params={{ businessId, orderId: r.order.id }} className={className}>
      {t('prq.detail.openOrder')}
    </Link>
  )
}

export function FileIcon() {
  return (
    <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden className="shrink-0 text-ink-dim">
      <path d="M9 2H4.5A1.5 1.5 0 003 3.5v9A1.5 1.5 0 004.5 14h7a1.5 1.5 0 001.5-1.5V6L9 2zM9 2v4h4" stroke="currentColor" strokeWidth="1.3" strokeLinejoin="round" />
    </svg>
  )
}
