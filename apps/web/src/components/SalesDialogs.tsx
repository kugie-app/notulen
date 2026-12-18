import { useMemo, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Button, Checkbox, Combobox, DateInput, Dialog, formatIDR, MoneyInput, Select, Textarea, TextField, toCents } from '@notulen/ui'
import { api, biz, isApiError } from '../lib/api'
import { today } from '../lib/dates'
import { errorMessage } from '../lib/errors'
import { useSave } from '../lib/mutation'
import { formatQty } from '../lib/qty'
import { useBusiness } from '../lib/queries'
import { salesKeys, useDeposits, type ConvertRequest, type Invoice, type PaymentClaim, type SalesLine, type SendInvoiceRequest, type SendInvoiceResult } from '../lib/sales'
import { QtyInput } from './InventoryLines'
import { useBankOptions } from './SalesShared'

const splitAddrs = (s: string) =>
  s
    .split(/[,;\s]+/)
    .map((x) => x.trim())
    .filter(Boolean)

/**
 * "Kirim lewat email" (Paper S5) and payment reminders. The server enforces
 * the daily customer-email cap; a 402 email_limit_reached is explained in
 * the dialog instead of a toast.
 */
export function SendInvoiceDialog({ businessId, invoice, mode, open, onClose }: { businessId: string; invoice: Invoice; mode: 'invoice' | 'reminder'; open: boolean; onClose: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  const business = useBusiness(businessId).data
  const vars = { number: invoice.number, business: business?.name ?? '', customer: invoice.contact_name, amount: formatIDR(invoice.balance), due: formatDate(invoice.due_date, locale, 'long') }
  const [to, setTo] = useState(invoice.buyer_email)
  const [cc, setCc] = useState('')
  const [subject, setSubject] = useState(() => t(mode === 'invoice' ? 'sales.send.subject' : 'sales.remind.subject', vars))
  const [message, setMessage] = useState(() => t(mode === 'invoice' ? 'sales.send.message' : 'sales.remind.message', vars))
  const [attach, setAttach] = useState(mode === 'invoice')
  const send = useSave({
    mutationFn: (body: SendInvoiceRequest, ctx) => api.post<SendInvoiceResult>(biz(businessId, `/sales/invoices/${invoice.id}/${mode === 'invoice' ? 'send' : 'remind'}`), body, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'email-log']],
    success: (r) => t('sales.send.sent', { to: r.to.join(', ') }),
    quietCodes: ['email_limit_reached', 'storage_unavailable'],
    onSuccess: onClose,
  })
  const limit = isApiError(send.error) && send.error.code === 'email_limit_reached'
  const storage = isApiError(send.error) && send.error.code === 'storage_unavailable'
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={t(mode === 'invoice' ? 'sales.send.title' : 'sales.remind.title', { number: invoice.number })}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button
            label={t(mode === 'invoice' ? 'sales.send.button' : 'sales.remind.button')}
            loading={send.isPending}
            onClick={() => send.mutate({ to: splitAddrs(to), cc: splitAddrs(cc), subject, message, attach_pdf: attach })}
          />
        </>
      }
    >
      <TextField label={t('sales.send.to')} value={to} onChange={(e) => setTo(e.target.value)} error={send.fieldErrors.to} helper={t('sales.send.toHelp')} />
      <TextField label={t('sales.send.cc')} value={cc} onChange={(e) => setCc(e.target.value)} error={send.fieldErrors.cc} />
      <TextField label={t('sales.send.subjectLabel')} value={subject} onChange={(e) => setSubject(e.target.value)} />
      <Textarea label={t('sales.send.messageLabel')} value={message} rows={5} onChange={(e) => setMessage(e.target.value)} />
      <Checkbox checked={attach} onChange={setAttach} label={t('sales.send.attachPdf')} />
      {limit && (
        <div className="flex flex-col gap-1 rounded-[8px] bg-warning-tint px-4 py-3">
          <p className="text-[13px] font-medium text-warning">{t('sales.send.limitTitle')}</p>
          <p className="text-[12px] leading-4 text-ink-dim">{t('sales.send.limitBody')}</p>
        </div>
      )}
      {storage && <p className="text-[12px] text-negative">{t('sales.send.storageBody')}</p>}
      {send.error && !limit && !storage && !send.fieldErrors.to && !send.fieldErrors.cc && isApiError(send.error) && send.error.status < 500 && (
        <p className="text-[12px] text-negative">{errorMessage(send.error, t)}</p>
      )}
    </Dialog>
  )
}

/** Uses a customer's down payment or credit on an invoice. */
export function ApplyDepositDialog({ businessId, invoice, open, onClose }: { businessId: string; invoice: Invoice; open: boolean; onClose: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  const deposits = useDeposits(businessId, { contact_id: invoice.contact_id, open: true }, open)
  const [depositId, setDepositId] = useState<string | null>(null)
  const [date, setDate] = useState(today())
  const [amount, setAmount] = useState('')
  const rows = deposits.data ?? []
  const chosen = rows.find((d) => d.id === depositId) ?? null
  const suggested = (dep: { balance: string }) => ((toCents(dep.balance) ?? 0n) < (toCents(invoice.balance) ?? 0n) ? dep.balance : invoice.balance)
  const apply = useSave({
    mutationFn: (v: { id: string; amount: string }, ctx) => api.post(biz(businessId, `/sales/deposits/${v.id}/apply`), { invoice_id: invoice.id, date, amount: v.amount }, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'sales.deposit.applied',
    onSuccess: onClose,
  })
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t('sales.deposit.applyTitle', { number: invoice.number })}
      description={t('sales.deposit.applyBody', { balance: formatIDR(invoice.balance) })}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('sales.deposit.apply')} disabled={!chosen || !amount} loading={apply.isPending} onClick={() => chosen && apply.mutate({ id: chosen.id, amount })} />
        </>
      }
    >
      {deposits.isPending ? (
        <p className="text-[13px] text-ink-faint">{t('common.loading')}</p>
      ) : rows.length === 0 ? (
        <p className="text-[13px] text-ink-dim">{t('sales.deposit.noneOpen')}</p>
      ) : (
        <>
          <Select
            label={t('sales.deposit.choose')}
            value={depositId}
            options={rows.map((d) => ({ value: d.id, label: `${d.number} · ${formatDate(d.date, locale)}`, hint: formatIDR(d.balance) }))}
            onChange={(v) => {
              setDepositId(v)
              const d = rows.find((x) => x.id === v)
              if (d) setAmount(suggested(d))
            }}
          />
          <div className="grid grid-cols-2 gap-4">
            <DateInput label={t('sales.field.date')} value={date} onChange={setDate} error={apply.fieldErrors.date} />
            <MoneyInput label={t('sales.field.amount')} value={amount} onChange={setAmount} error={apply.fieldErrors.amount} />
          </div>
        </>
      )}
    </Dialog>
  )
}

export interface ConvertSource {
  line: SalesLine
  /** What is still open; null when the server does not report it (it checks on save) */
  remaining: string | null
}

/**
 * Converts a document's lines to the next step (quote → order, order →
 * delivery or invoice, delivery → invoice) with partial quantities. Every
 * line starts at what remains; set a line to 0 to leave it out.
 */
export function ConvertDialog({
  open,
  onClose,
  title,
  description,
  sources,
  confirm,
  allowDraft,
  pending,
  error,
  onConfirm,
}: {
  open: boolean
  onClose: () => void
  title: string
  description?: string
  sources: ConvertSource[]
  confirm: string
  allowDraft?: boolean
  pending: boolean
  error?: unknown
  onConfirm: (req: ConvertRequest) => void
}) {
  const t = useT()
  const { locale } = useLocale()
  const initial = useMemo(() => new Map(sources.map((s) => [s.line.id, s.remaining ?? s.line.qty])), [sources])
  const [qty, setQty] = useState(initial)
  const [date, setDate] = useState(today())
  const [draft, setDraft] = useState(false)
  const selected = sources.filter((s) => (toCents(qty.get(s.line.id) ?? '0') ?? 0n) > 0n)
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={title}
      description={description}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button
            label={confirm}
            loading={pending}
            disabled={selected.length === 0}
            onClick={() => onConfirm({ date, draft: allowDraft ? draft : undefined, lines: selected.map((s) => ({ source_line_id: s.line.id, qty: qty.get(s.line.id) ?? '0' })) })}
          />
        </>
      }
    >
      <DateInput label={t('sales.field.date')} value={date} onChange={setDate} className="w-48" />
      <div className="overflow-hidden rounded-[8px] border border-border">
        <div className="grid grid-cols-[1fr_90px_90px_120px] gap-3 bg-canvas px-4 py-2 text-[12px] text-ink-faint">
          <p>{t('sales.line.item')}</p>
          <p className="text-right">{t('sales.line.qty')}</p>
          <p className="text-right">{t('sales.convert.remaining')}</p>
          <p className="text-right">{t('sales.convert.take')}</p>
        </div>
        {sources.map((s) => (
          <div key={s.line.id} className="grid grid-cols-[1fr_90px_90px_120px] items-center gap-3 border-t border-border px-4 py-1.5 text-[13px]">
            <p className="truncate text-ink">{s.line.description}</p>
            <p className="text-right font-mono text-ink-dim">{formatQty(s.line.qty, locale)}</p>
            <p className="text-right font-mono text-ink-dim">{s.remaining === null ? '–' : formatQty(s.remaining, locale)}</p>
            <QtyInput bare value={qty.get(s.line.id) ?? ''} aria-label={t('sales.convert.take')} onChange={(v) => setQty((m) => new Map(m).set(s.line.id, v))} />
          </div>
        ))}
      </div>
      {allowDraft && <Checkbox checked={draft} onChange={setDraft} label={t('sales.convert.asDraft')} />}
      {Boolean(error) && <p className="text-[12px] text-negative">{errorMessage(error, t)}</p>}
    </Dialog>
  )
}

/** Accepts a "Saya sudah bayar" claim: records the payment into a bank account. */
export function AcceptClaimDialog({ businessId, claim, open, onClose }: { businessId: string; claim: PaymentClaim; open: boolean; onClose: () => void }) {
  const t = useT()
  const banks = useBankOptions(businessId)
  const [account, setAccount] = useState<string | null>(null)
  const [date, setDate] = useState(claim.paid_date.slice(0, 10))
  const [amount, setAmount] = useState(claim.amount)
  const accept = useSave({
    mutationFn: (_: void, ctx) => api.post(biz(businessId, `/sales/payment-claims/${claim.id}/accept`), { account_id: account, date, amount }, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'ledger'], ['biz', businessId, 'actions']],
    success: 'sales.claim.accepted',
    onSuccess: onClose,
  })
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t('sales.claim.acceptTitle', { number: claim.invoice_number })}
      description={t('sales.claim.acceptBody', { payer: claim.payer_name })}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('sales.claim.accept')} loading={accept.isPending} onClick={() => accept.mutate()} />
        </>
      }
    >
      <Combobox label={t('sales.field.bankAccount')} value={account} options={banks.options} onChange={setAccount} placeholder={t('sales.field.bankDefault')} error={accept.fieldErrors.account_id} />
      <div className="grid grid-cols-2 gap-4">
        <DateInput label={t('sales.claim.bankDate')} value={date} onChange={setDate} error={accept.fieldErrors.date} />
        <MoneyInput label={t('sales.claim.bankAmount')} value={amount} onChange={setAmount} error={accept.fieldErrors.amount} />
      </div>
      <p className="text-[12px] leading-4 text-ink-faint">{t('sales.claim.acceptNote')}</p>
    </Dialog>
  )
}
