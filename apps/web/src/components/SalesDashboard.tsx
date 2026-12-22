import { useMemo, useRef, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { FloatingCard, formatIDR, HoverPreview, OpenArrow, toCents } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { can } from '../lib/grants'
import { useSave } from '../lib/mutation'
import { useBusiness } from '../lib/queries'
import { salesKeys, useInvoices, type InvoiceRow, type SendInvoiceResult } from '../lib/sales'

const OPEN = new Set(['unpaid', 'partial', 'overdue', 'awaiting_bank'])

/** Open invoices for the piutang preview: overdue first, then by balance. */
export function topReceivables(rows: InvoiceRow[], n = 5): InvoiceRow[] {
  return rows
    .filter((r) => OPEN.has(r.status))
    .sort((a, b) => {
      const o = Number(b.status === 'overdue') - Number(a.status === 'overdue')
      if (o !== 0) return o
      const d = (toCents(b.balance) ?? 0n) - (toCents(a.balance) ?? 0n)
      return d > 0n ? 1 : d < 0n ? -1 : 0
    })
    .slice(0, n)
}

/**
 * The action slot of the dashboard's Piutang card (PRO-2007): an arrow to the
 * invoice list that, on hover, previews the largest open invoices with a
 * one-tap reminder each (sent to the customer's email on file).
 */
export function ReceivablesAction({ businessId }: { businessId: string }) {
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const allowed = can(grants, 'sales')
  const [show, setShow] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const anchor = useRef<HTMLDivElement>(null)
  const list = useInvoices(businessId, {}, allowed && show)
  const rows = useMemo(() => topReceivables(list.data ?? []), [list.data])
  const [sent, setSent] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState<string | null>(null)
  const remind = useSave({
    mutationFn: (id: string, ctx) => api.post<SendInvoiceResult>(biz(businessId, `/sales/invoices/${id}/remind`), {}, ctx),
    invalidate: () => [salesKeys.all(businessId)],
    success: (r) => t('sales.send.sent', { to: r.to.join(', ') }),
    onSuccess: (_, id) => setSent((s) => new Set(s).add(id)),
  })
  if (!allowed) return null
  const enter = () => {
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setShow(true), 250)
  }
  const leave = () => {
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setShow(false), 200)
  }
  return (
    <div ref={anchor} className="relative" onMouseEnter={enter} onMouseLeave={leave}>
      <Link to="/b/$businessId/sales/invoices" params={{ businessId }} search={{ tab: 'unpaid' }} aria-label={t('common.open')}>
        <OpenArrow />
      </Link>
      <FloatingCard anchor={anchor} open={show} align="end" interactive onMouseEnter={enter} onMouseLeave={leave}>
          <HoverPreview caret="none" title={t('sales.dash.receivables')} summary={rows.length ? t('sales.dash.receivablesHint') : undefined}>
            {list.isPending ? (
              <p className="py-2 text-[13px] text-ink-faint">{t('common.loading')}</p>
            ) : rows.length === 0 ? (
              <p className="py-2 text-[13px] text-ink-faint">{t('sales.dash.noReceivables')}</p>
            ) : (
              rows.map((r) => (
                <div key={r.id} className="flex items-center gap-3 py-2">
                  <Link to="/b/$businessId/sales/invoices/$invoiceId" params={{ businessId, invoiceId: r.id }} className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <p className="truncate text-[13px] text-ink">{r.contact_name}</p>
                    <p className={r.status === 'overdue' ? 'text-[12px] text-negative' : 'text-[12px] text-ink-faint'}>
                      {r.number} · {formatDate(r.due_date, locale)}
                    </p>
                  </Link>
                  <p className="font-mono text-[13px] font-medium text-ink">{formatIDR(r.balance, { symbol: false })}</p>
                  {can(grants, 'sales', 'edit') && r.status !== 'awaiting_bank' && (
                    <button
                      type="button"
                      disabled={sent.has(r.id) || (remind.isPending && busy === r.id)}
                      className="shrink-0 rounded-[6px] border border-border-strong px-2 py-1 text-[12px] text-ink hover:border-ink disabled:text-ink-faint"
                      onClick={() => {
                        setBusy(r.id)
                        remind.mutate(r.id)
                      }}
                    >
                      {sent.has(r.id) ? t('sales.dash.reminded') : t('sales.dash.remind')}
                    </button>
                  )}
                </div>
              ))
            )}
          </HoverPreview>
      </FloatingCard>
    </div>
  )
}
