import { useQueries } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, DateInput, formatIDR, MoneyInput, Select, toCents } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { today } from '../../lib/dates'
import { useAccountOptions } from '../../lib/ledger'
import { useSave } from '../../lib/mutation'
import { purKeys, sumMoney, usePurchaseList, type Bill, type Deposit, type Payment, type PurchaseReturn } from '../../lib/purchases'
import { Notice } from '../AuthLayout'
import { usePayFromOptions } from './common'
import { errorMessage } from '../../lib/errors'

/**
 * Paper aWR's "Catat pembayaran" panel: pay one bill from a cash or bank
 * account, with bank charges and a preview of the journal it creates.
 */
export function RecordPaymentPanel({ businessId, bill }: { businessId: string; bill: Bill }) {
  const t = useT()
  const payFrom = usePayFromOptions(businessId)
  const accounts = useAccountOptions(businessId)
  const [accountId, setAccountId] = useState<string>('')
  const [date, setDate] = useState(today())
  const [amount, setAmount] = useState(bill.balance)
  const [charges, setCharges] = useState('')
  const account = accountId || payFrom.options[0]?.value || ''
  const acc = accounts.byId.get(account)

  const over = (toCents(amount) ?? 0n) > (toCents(bill.balance) ?? 0n)
  const save = useSave({
    mutationFn: (_: void, ctx) =>
      api.post<Payment>(
        biz(businessId, '/purchase-payments'),
        {
          date,
          supplier_id: bill.supplier_id,
          account_id: account,
          method: 'bank_transfer',
          amount: amount || '0',
          bank_charges: charges || '0',
          allocations: [{ bill_id: bill.id, amount: over ? bill.balance : amount || '0', discount: '0' }],
        },
        ctx,
      ),
    invalidate: () => [purKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'purchases.pay.recorded',
    onSuccess: () => {
      setCharges('')
    },
  })
  const fe = save.fieldErrors
  const out = sumMoney([amount, charges])
  const money = (v: string) => formatIDR(v, { symbol: false })

  return (
    <div className="flex w-[360px] shrink-0 flex-col gap-4 self-start rounded-lg border border-border bg-surface p-5 shadow-[0_12px_32px_#191E271A] max-[1180px]:w-full">
      <p className="text-[14px] leading-[18px] font-semibold text-ink">{t('purchases.pay.title')}</p>
      <Select label={t('purchases.pay.from')} value={account} onChange={setAccountId} options={payFrom.options} placeholder={t('purchases.pay.pickAccount')} error={fe.account_id} />
      <div className="flex gap-3">
        <DateInput className="min-w-0 flex-1" label={t('purchases.pay.date')} value={date} onChange={setDate} min={bill.date.slice(0, 10)} error={fe.date} />
        <MoneyInput className="min-w-0 flex-1" label={t('purchases.pay.amount')} value={amount} onChange={setAmount} error={fe.amount ?? fe['allocations.0.amount']} />
      </div>
      <MoneyInput label={t('purchases.pay.charges')} value={charges} onChange={setCharges} error={fe.bank_charges} />
      {over && <p className="text-[12px] text-ink-dim">{t('purchases.pay.overNote')}</p>}
      <div className="flex flex-col gap-[6px] rounded-md bg-canvas p-3">
        <p className="text-[12px] text-ink-faint">{t('purchases.pay.journal')}</p>
        <JournalLine label={t('purchases.pay.ap')} side="D" value={money(over ? bill.balance : amount || '0')} />
        {over && <JournalLine label={t('purchases.pay.depositAccount')} side="D" value={money(sumMoney([amount, `-${bill.balance}`]))} />}
        {toCents(charges) ? <JournalLine label={t('purchases.pay.chargesAccount')} side="D" value={money(charges)} /> : null}
        <JournalLine label={acc ? `${acc.code} ${acc.name}` : t('purchases.pay.bank')} side="K" value={money(out)} />
      </div>
      {save.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
      <Button size="sm" fullWidth label={t('purchases.pay.submit')} loading={save.isPending} disabled={!account || !toCents(amount)} onClick={() => save.mutate()} />
    </div>
  )
}

function JournalLine({ label, side, value }: { label: string; side: 'D' | 'K'; value: string }) {
  return (
    <div className="flex items-baseline justify-between gap-3 text-[12px]">
      <span className={side === 'K' ? 'pl-3 text-ink-dim' : 'text-ink'}>{label}</span>
      <span className="font-mono text-ink">
        {side} {value}
      </span>
    </div>
  )
}

/** Max documents fetched one by one to find what settled a bill. */
const SETTLE_CAP = 20

export interface Settlement {
  kind: 'payment' | 'deposit' | 'return'
  id: string
  number: string
  date: string
  amount: string
}

/**
 * Payments, down payment applications and returns that settled a bill.
 * GET /purchase-bills/{id} only carries the totals (paid, credited), so this
 * lists the supplier's documents and reads up to SETTLE_CAP of each.
 */
export function useBillSettlements(businessId: string, bill: Bill) {
  const filter = { supplier_id: bill.supplier_id, from: bill.date.slice(0, 10) }
  const pays = usePurchaseList(businessId, 'purchase-payments', filter)
  const deps = usePurchaseList(businessId, 'purchase-deposits', { supplier_id: bill.supplier_id })
  const rets = usePurchaseList(businessId, 'purchase-returns', filter)
  const pick = (rows: { id: string; status: string }[] | undefined) => (rows ?? []).filter((r) => r.status !== 'void').slice(0, SETTLE_CAP)
  const pq = useQueries({
    queries: pick(pays.data).map((r) => ({
      queryKey: purKeys.doc(businessId, 'purchase-payments', r.id),
      queryFn: ({ signal }: { signal: AbortSignal }) => api.get<Payment>(biz(businessId, `/purchase-payments/${r.id}`), undefined, signal),
    })),
  })
  const dq = useQueries({
    queries: pick(deps.data).map((r) => ({
      queryKey: purKeys.doc(businessId, 'purchase-deposits', r.id),
      queryFn: ({ signal }: { signal: AbortSignal }) => api.get<Deposit>(biz(businessId, `/purchase-deposits/${r.id}`), undefined, signal),
    })),
  })
  const rq = useQueries({
    queries: pick(rets.data).map((r) => ({
      queryKey: purKeys.doc(businessId, 'purchase-returns', r.id),
      queryFn: ({ signal }: { signal: AbortSignal }) => api.get<PurchaseReturn>(biz(businessId, `/purchase-returns/${r.id}`), undefined, signal),
    })),
  })
  const pending = pays.isPending || deps.isPending || rets.isPending || [...pq, ...dq, ...rq].some((q) => q.isPending)
  const truncated = [pays.data, deps.data, rets.data].some((d) => (d?.length ?? 0) > SETTLE_CAP)
  const items: Settlement[] = []
  for (const q of pq) {
    const p = q.data
    if (!p || p.status === 'void') continue
    for (const a of p.allocations ?? []) if (a.bill_id === bill.id) items.push({ kind: 'payment', id: p.id, number: p.number, date: p.date, amount: sumMoney([a.amount, a.discount]) })
  }
  for (const q of dq) {
    const d = q.data
    if (!d || d.status === 'void') continue
    for (const a of d.applications ?? []) if (a.bill_id === bill.id) items.push({ kind: 'deposit', id: d.id, number: d.number, date: a.date, amount: a.amount })
  }
  for (const q of rq) {
    const r = q.data
    if (r && r.status !== 'void' && r.bill_id === bill.id) items.push({ kind: 'return', id: r.id, number: r.number, date: r.date, amount: r.applied_to_bill })
  }
  items.sort((a, b) => a.date.localeCompare(b.date))
  return { items, pending, truncated }
}

/** List of what settled the bill, under the totals. */
export function BillSettlements({ businessId, bill }: { businessId: string; bill: Bill }) {
  const t = useT()
  const { locale } = useLocale()
  const s = useBillSettlements(businessId, bill)
  const settled = useMemo(() => sumMoney([bill.paid, bill.credited]), [bill.paid, bill.credited])
  if (!toCents(settled) && !s.items.length) return null
  return (
    <div className="flex flex-col gap-2 rounded-[10px] border border-border p-4">
      <p className="text-[13px] font-medium text-ink">{t('purchases.settle.title')}</p>
      {s.pending ? (
        <p className="text-[12px] text-ink-faint">{t('common.loading')}</p>
      ) : s.items.length === 0 ? (
        <p className="text-[12px] text-ink-faint">{t('purchases.settle.none')}</p>
      ) : (
        s.items.map((x) => (
          <div key={`${x.kind}-${x.id}-${x.date}`} className="flex items-baseline gap-3 text-[13px]">
            <span className="w-24 shrink-0 text-ink-dim">{formatDate(x.date, locale)}</span>
            <span className="w-28 shrink-0 text-ink-faint">{t(`purchases.settle.${x.kind}`)}</span>
            {x.kind === 'payment' ? (
              <Link to="/b/$businessId/purchases/payments/$paymentId" params={{ businessId, paymentId: x.id }} className="font-mono text-ink hover:underline">
                {x.number}
              </Link>
            ) : x.kind === 'deposit' ? (
              <Link to="/b/$businessId/purchases/deposits/$depositId" params={{ businessId, depositId: x.id }} className="font-mono text-ink hover:underline">
                {x.number}
              </Link>
            ) : (
              <Link to="/b/$businessId/purchases/returns/$returnId" params={{ businessId, returnId: x.id }} className="font-mono text-ink hover:underline">
                {x.number}
              </Link>
            )}
            <span className="flex-1" />
            <Amount value={x.amount} symbol={false} className="text-[13px]" />
          </div>
        ))
      )}
      {s.truncated && <p className="text-[11px] text-ink-faint">{t('purchases.settle.truncated', { n: SETTLE_CAP })}</p>}
    </div>
  )
}
