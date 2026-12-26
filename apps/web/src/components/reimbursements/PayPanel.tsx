import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Checkbox, Combobox, cx, DateInput, EmptyState, formatIDR, TotalRow } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { today } from '../../lib/dates'
import { useKeys } from '../../lib/keys'
import { useAccountOptions } from '../../lib/ledger'
import { useSave } from '../../lib/mutation'
import { payGroups, rmbChanged, totalOf, type ReimbursementRow } from '../../lib/reimbursements'
import type { AccountRow } from '../../lib/types'
import { isMac } from '../CommandPalette'
import { Avatar } from './Shared'

const cashBank = (a: AccountRow) => a.category === 'cash_bank' || a.category === 'credit_card'

/** Approved requests by person, and the payment for the chosen ones. */
export function PayList({ businessId, rows, canPay, first }: { businessId: string; rows: ReimbursementRow[]; canPay: boolean; first?: string }) {
  const t = useT()
  const { locale } = useLocale()
  const qc = useQueryClient()
  const groups = payGroups(rows)
  const [picked, setPicked] = useState<ReadonlySet<string>>(() => new Set(first ? [first] : []))
  const [account, setAccount] = useState<string | null>(null)
  const [date, setDate] = useState(today())
  const accounts = useAccountOptions(businessId, cashBank)
  // Only what is still payable: someone else may have paid part of it.
  const chosen = groups.map((g) => ({ ...g, rows: g.rows.filter((r) => picked.has(r.id)) })).filter((g) => g.rows.length > 0)
  const ids = chosen.flatMap((g) => g.rows.map((r) => r.id))
  const toggle = (list: string[], on: boolean) =>
    setPicked((p) => {
      const n = new Set(p)
      for (const id of list) if (on) n.add(id)
        else n.delete(id)
      return n
    })
  const pay = useSave({
    mutationFn: (v: { date: string; account_id: string | null; reimbursement_ids: string[] }, ctx) => api.post(biz(businessId, '/reimbursement-payments'), v, { idempotencyKey: ctx.idempotencyKey }),
    invalidate: () => rmbChanged(businessId),
    success: 'rmb.pay.saved',
    onSuccess: () => {
      setPicked(new Set())
      void qc.invalidateQueries({ queryKey: ['biz', businessId, 'ledger'] })
    },
  })
  const ready = canPay && ids.length > 0 && Boolean(account) && Boolean(date) && !pay.isPending
  const submit = () => {
    if (ready) pay.mutate({ date, account_id: account, reimbursement_ids: ids })
  }
  useKeys({ 'mod+enter': submit })
  if (groups.length === 0)
    return (
      <div className="rounded-[10px] border border-border">
        <EmptyState title={t('rmb.pay.empty')} />
      </div>
    )
  return (
    <div className="grid grid-cols-1 items-start gap-6 xl:grid-cols-[minmax(0,1fr)_340px]">
      <div className="flex flex-col gap-4">
        {groups.map((g) => {
          const list = g.rows.map((r) => r.id)
          const all = list.every((id) => picked.has(id))
          return (
            <section key={g.key} className="overflow-hidden rounded-[10px] border border-border">
              <header className="flex items-center gap-3 bg-canvas px-4 py-3">
                {canPay && <span title={t('rmb.pay.selectAll', { name: g.name })}><Checkbox checked={all} onChange={(v) => toggle(list, v)} /></span>}
                <Avatar name={g.name} />
                <div className="flex min-w-0 flex-1 flex-col">
                  <p className="truncate text-[14px] font-medium text-ink">{g.name}</p>
                  <p className={cx('truncate text-[12px]', g.payout.account ? 'font-mono text-ink-dim' : 'text-warning')}>{g.payout.account ? `${g.payout.bank} ${g.payout.account}` : t('rmb.step.noAccount')}</p>
                </div>
                <Amount value={totalOf(g.rows)} className="text-[14px] font-semibold" />
              </header>
              {g.rows.map((r) => (
                <div key={r.id} className="flex items-center gap-3 border-t border-border px-4 py-2.5">
                  {canPay && <Checkbox checked={picked.has(r.id)} onChange={(v) => toggle([r.id], v)} />}
                  <Link to="/b/$businessId/reimbursements/$reimbursementId" params={{ businessId, reimbursementId: r.id }} className="flex min-w-0 flex-1 flex-col hover:underline">
                    <span className="truncate text-[14px] text-ink">{r.title}</span>
                    <span className="text-[12px] text-ink-dim">
                      <span className="font-mono">{r.number}</span> · {t('rmb.pay.approvedOn', { date: formatDate(r.approved_on, locale, 'short') })}
                    </span>
                  </Link>
                  <Amount value={r.total} symbol={false} className="text-[13px]" />
                </div>
              ))}
            </section>
          )
        })}
      </div>
      {canPay && (
        <aside className="flex flex-col gap-4 rounded-[12px] border border-border p-5 xl:sticky xl:top-7">
          <h2 className="text-[14px] font-semibold text-ink">{t('rmb.pay.title')}</h2>
          <Combobox label={t('rmb.pay.from')} placeholder={t('rmb.pay.from.placeholder')} value={account} onChange={setAccount} options={accounts.options} error={pay.fieldErrors.account_id} />
          <DateInput label={t('rmb.pay.date')} value={date} max={today()} onChange={setDate} error={pay.fieldErrors.date} />
          {chosen.length > 0 && (
            <div className="flex flex-col gap-2 rounded-[10px] bg-canvas p-4">
              {chosen.map((g) => (
                <TotalRow key={g.key} label={g.name} value={formatIDR(totalOf(g.rows))} />
              ))}
              <TotalRow emphasis label={t('rmb.pay.transfers', { n: chosen.length })} value={formatIDR(totalOf(chosen.flatMap((g) => g.rows)))} />
            </div>
          )}
          {pay.fieldErrors.reimbursement_ids && <p className="text-[12px] text-negative">{pay.fieldErrors.reimbursement_ids}</p>}
          <p className="text-[12px] leading-4 text-ink-dim">{t('rmb.pay.note')}</p>
          <Button fullWidth label={chosen.length ? t('rmb.pay.submit', { n: chosen.length }) : t('rmb.pay.title')} shortcut={isMac ? '⌘↵' : 'Ctrl ↵'} disabled={!ready} loading={pay.isPending} onClick={submit} />
          <p className="text-[12px] leading-4 text-ink-dim">{t('rmb.pay.after')}</p>
        </aside>
      )}
    </div>
  )
}
