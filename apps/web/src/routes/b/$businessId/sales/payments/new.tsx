import { useEffect, useMemo, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import {
  Breadcrumb,
  Checkbox,
  Combobox,
  DateInput,
  EmptyState,
  formatIDR,
  fromCents,
  MoneyInput,
  PageContent,
  Select,
  Spinner,
  sumAmounts,
  Textarea,
  TextField,
  toCents,
  TopBar,
  TotalRow,
} from '@notulen/ui'
import { InvoiceStatusBadge, useBankOptions, useCustomerOptions } from '../../../../../components/SalesShared'
import { api, biz } from '../../../../../lib/api'
import { today } from '../../../../../lib/dates'
import { useSave } from '../../../../../lib/mutation'
import { useUnsaved } from '../../../../../lib/unsaved'
import { PAYMENT_METHODS, pphBaseLeft, salesKeys, useInvoice, useInvoices, withholdingAmount, type InvoiceRow, type Payment, type PaymentInput, type PaymentMethod } from '../../../../../lib/sales'
import { formatRate, useTaxes } from '../../../../../lib/tax'
import { SaveButton } from '../../../../../components/SaveButton'
import { splitIds } from '../../../../../lib/bulk'

export const Route = createFileRoute('/b/$businessId/sales/payments/new')({
  validateSearch: (s: Record<string, unknown>): { contact_id?: string; invoice_id?: string; invoice_ids?: string } => ({
    contact_id: typeof s.contact_id === 'string' ? s.contact_id : undefined,
    invoice_id: typeof s.invoice_id === 'string' ? s.invoice_id : undefined,
    invoice_ids: typeof s.invoice_ids === 'string' ? s.invoice_ids : undefined,
  }),
  component: NewPayment,
})

interface Wh {
  on: boolean
  tax_id: string | null
  base: string
  amount: string
  slip_number: string
  slip_date: string
}

interface Row {
  pay: boolean
  amount: string
  wh: Wh
}

const OPEN = new Set(['unpaid', 'partial', 'overdue', 'awaiting_bank'])
const noWh: Wh = { on: false, tax_id: null, base: '', amount: '', slip_number: '', slip_date: '' }

/**
 * Penerimaan: one customer, one or more of their open invoices, with PPh
 * withheld per invoice (bukti potong), bank charges and the account the
 * money landed in.
 */
function NewPayment() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const customers = useCustomerOptions(businessId)
  const banks = useBankOptions(businessId)
  const [contactId, setContactId] = useState<string | null>(search.contact_id ?? null)
  const [date, setDate] = useState(today())
  const [accountId, setAccountId] = useState<string | null>(null)
  const [method, setMethod] = useState<PaymentMethod>('bank_transfer')
  const [received, setReceived] = useState('')
  const [charges, setCharges] = useState('')
  const [reference, setReference] = useState('')
  const [notes, setNotes] = useState('')
  const [sendReceipt, setSendReceipt] = useState(false)
  const [rows, setRows] = useState<Record<string, Row>>({})
  const unsaved = useUnsaved([contactId, date, accountId, method, received, charges, reference, notes, sendReceipt, rows])
  const invoices = useInvoices(businessId, { contact_id: contactId ?? undefined }, Boolean(contactId))
  const open = useMemo(
    () => (invoices.data ?? []).filter((i) => OPEN.has(i.status)).sort((a, b) => a.due_date.localeCompare(b.due_date) || a.number.localeCompare(b.number)),
    [invoices.data],
  )

  // Preselect the invoices the screen was opened from.
  const from = search.invoice_ids ?? search.invoice_id
  useEffect(() => {
    const ids = splitIds(from)
    const picked = open.filter((i) => ids.includes(i.id))
    if (picked.length) setRows((r) => ({ ...Object.fromEntries(picked.map((i) => [i.id, { pay: true, amount: i.balance, wh: noWh }])), ...r }))
  }, [open, from])

  const row = (id: string): Row => rows[id] ?? { pay: false, amount: '', wh: noWh }
  const setRow = (id: string, patch: Partial<Row>) => setRows((r) => ({ ...r, [id]: { ...row(id), ...patch } }))
  const chosen = open.filter((i) => row(i.id).pay)
  const applied = sumAmounts(chosen.map((i) => row(i.id).amount || '0'))
  const withheld = sumAmounts(chosen.map((i) => (row(i.id).wh.on ? row(i.id).wh.amount || '0' : '0')))
  const net = fromCents((toCents(applied) ?? 0n) - (toCents(withheld) ?? 0n) - (toCents(charges || '0') ?? 0n))
  const over = received ? (toCents(received) ?? 0n) - (toCents(net) ?? 0n) : 0n

  const save = useSave({
    mutationFn: (body: PaymentInput, ctx) => api.post<Payment>(biz(businessId, '/sales/payments'), body, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'sales.payment.saved',
    onSuccess: (p) => {
      unsaved.markSaved()
      void navigate({ to: '/b/$businessId/sales/payments/$paymentId', params: { businessId, paymentId: p.id } })
    },
  })
  const fe = save.fieldErrors
  const submit = () =>
    save.mutate({
      date,
      contact_id: contactId ?? '',
      account_id: accountId,
      payment_method: method,
      amount: received || null,
      bank_charges: charges || '0',
      reference,
      notes,
      send_receipt: sendReceipt,
      lines: chosen.map((i) => {
        const r = row(i.id)
        return {
          invoice_id: i.id,
          amount: r.amount || '0',
          withholdings: r.wh.on
            ? [{ tax_id: r.wh.tax_id, kind: '', rate: '0', base: r.wh.base || '0', amount: r.wh.amount || '0', slip_number: r.wh.slip_number, slip_date: r.wh.slip_date || null }]
            : [],
        }
      }),
    })

  return (
    <>
      {unsaved.dialog}
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="l" to="/b/$businessId/sales/payments" params={{ businessId }} className="hover:text-ink">
                {t('sales.payments')}
              </Link>,
              t('sales.payment.new'),
            ]}
          />
        }
        actions={<SaveButton size="sm" label={t('sales.payment.save')} loading={save.isPending} disabled={chosen.length === 0 && !received} onClick={submit} />}
      />
      <PageContent>
        <div className="grid grid-cols-[minmax(0,1fr)_320px] gap-8 max-[1180px]:grid-cols-1">
          <div className="flex min-w-0 flex-col gap-6">
            <div className="grid grid-cols-3 gap-4 max-[900px]:grid-cols-1">
              <Combobox
                label={t('sales.field.customer')}
                value={contactId}
                options={customers.options}
                onChange={(v) => {
                  setContactId(v)
                  setRows({})
                }}
                error={fe.contact_id}
              />
              <DateInput label={t('sales.field.date')} value={date} onChange={setDate} error={fe.date} />
              <Combobox label={t('sales.field.bankAccount')} value={accountId} options={banks.options} onChange={setAccountId} placeholder={t('sales.field.bankDefault')} error={fe.account_id} />
            </div>

            {!contactId ? (
              <div className="rounded-[10px] border border-border bg-surface">
                <EmptyState title={t('sales.payment.pickCustomer')} />
              </div>
            ) : invoices.isPending ? (
              <div className="flex justify-center py-10">
                <Spinner />
              </div>
            ) : open.length === 0 ? (
              <div className="rounded-[10px] border border-border bg-surface">
                <EmptyState title={t('sales.payment.noOpen')} description={t('sales.payment.noOpenBody')} />
              </div>
            ) : (
              <div className="overflow-hidden rounded-[10px] border border-border bg-surface">
                <div className="flex items-center justify-between border-b border-border bg-canvas px-5 py-2.5">
                  <p className="text-[13px] font-medium text-ink">{t('sales.payment.openInvoices')}</p>
                  <button
                    type="button"
                    className="text-[13px] text-ink underline underline-offset-2"
                    onClick={() => setRows(Object.fromEntries(open.map((i) => [i.id, { ...row(i.id), pay: true, amount: i.balance }])))}
                  >
                    {t('sales.payment.payAll')}
                  </button>
                </div>
                {open.map((inv, idx) => (
                  <InvoiceLine
                    key={inv.id}
                    businessId={businessId}
                    inv={inv}
                    row={row(inv.id)}
                    onChange={(p) => setRow(inv.id, p)}
                    errors={fe}
                    index={chosen.findIndex((c) => c.id === inv.id)}
                    locale={locale}
                    last={idx === open.length - 1}
                  />
                ))}
              </div>
            )}
            {fe.lines && <p className="text-[12px] text-negative">{fe.lines}</p>}
          </div>

          <div className="flex flex-col gap-4">
            <section className="flex flex-col gap-4 rounded-[12px] border border-border bg-surface p-5">
              <Select label={t('sales.field.method')} value={method} options={PAYMENT_METHODS.map((m) => ({ value: m, label: t(`sales.method.${m}`) }))} onChange={setMethod} />
              <MoneyInput label={t('sales.payment.bankCharges')} value={charges} onChange={setCharges} error={fe.bank_charges} helper={t('sales.payment.bankChargesHelp')} />
              <MoneyInput
                label={t('sales.payment.received')}
                value={received}
                onChange={setReceived}
                placeholder={formatIDR(net, { symbol: false })}
                error={fe.amount}
                helper={over > 0n ? t('sales.payment.overpaid', { amount: formatIDR(fromCents(over)) }) : t('sales.payment.receivedHelp')}
              />
              <TextField label={t('sales.field.reference')} value={reference} onChange={(e) => setReference(e.target.value)} />
              <Textarea label={t('sales.field.notes')} value={notes} rows={2} onChange={(e) => setNotes(e.target.value)} />
              <Checkbox checked={sendReceipt} onChange={setSendReceipt} label={t('sales.payment.sendReceipt')} />
            </section>
            <section className="flex flex-col gap-2.5 rounded-[12px] bg-canvas p-5">
              <TotalRow label={t('sales.payment.applied')} value={formatIDR(applied)} />
              {(toCents(withheld) ?? 0n) > 0n && <TotalRow label={t('sales.payment.withheld')} value={formatIDR(`-${withheld}`)} />}
              {(toCents(charges || '0') ?? 0n) > 0n && <TotalRow label={t('sales.payment.bankCharges')} value={formatIDR(`-${charges}`)} />}
              <TotalRow label={t('sales.payment.intoBank')} value={formatIDR(received || net)} emphasis />
            </section>
          </div>
        </div>
      </PageContent>
    </>
  )
}

function InvoiceLine({
  businessId,
  inv,
  row,
  onChange,
  errors,
  index,
  locale,
  last,
}: {
  businessId: string
  inv: InvoiceRow
  row: Row
  onChange: (p: Partial<Row>) => void
  errors: Record<string, string>
  index: number
  locale: 'id' | 'en'
  last: boolean
}) {
  const t = useT()
  const taxes = useTaxes(businessId)
  const detail = useInvoice(businessId, row.wh.on ? inv.id : undefined)
  const pph = useMemo(() => (taxes.data ?? []).filter((x) => x.is_withholding && !x.is_archived && ['PPH23', 'PPH4_2', 'PPH22'].includes(x.kind)), [taxes.data])
  const err = (f: string) => (index >= 0 ? errors[`lines.${index}.${f}`] : undefined)
  const setWh = (p: Partial<Wh>) => {
    const wh = { ...row.wh, ...p }
    const rate = pph.find((x) => x.id === wh.tax_id)?.rate
    if (('tax_id' in p || 'base' in p) && rate && wh.base) wh.amount = withholdingAmount(wh.base, rate)
    onChange({ wh })
  }
  // Base defaults to the invoice DPP less the bases already withheld on earlier payments.
  useEffect(() => {
    if (row.wh.on && !row.wh.base && detail.data) {
      const base = pphBaseLeft(detail.data.dpp, detail.data.settlements)
      const rate = pph.find((x) => x.id === row.wh.tax_id)?.rate
      onChange({ wh: { ...row.wh, base, amount: rate ? withholdingAmount(base, rate) : row.wh.amount } })
    }
  }, [detail.data, row.wh, pph, onChange])

  return (
    <div className={last ? '' : 'border-b border-border'}>
      <div className="grid grid-cols-[28px_110px_minmax(0,1fr)_110px_130px_170px] items-center gap-3 px-5 py-2.5">
        <Checkbox checked={row.pay} onChange={(v) => onChange({ pay: v, amount: v ? row.amount || inv.balance : row.amount })} />
        <p className="font-mono text-[13px] text-ink-dim">{inv.number}</p>
        <div className="flex min-w-0 items-center gap-2">
          <p className="truncate text-[13px] text-ink-dim">{t('sales.payment.due', { date: formatDate(inv.due_date, locale) })}</p>
          <InvoiceStatusBadge status={inv.status} />
        </div>
        <p className="text-right font-mono text-[12px] text-ink-faint">{formatIDR(inv.total, { symbol: false })}</p>
        <p className="text-right font-mono text-[13px] text-ink">{formatIDR(inv.balance, { symbol: false })}</p>
        <MoneyInput bare value={row.amount} disabled={!row.pay} aria-label={t('sales.payment.payAmount')} error={err('amount')} onChange={(v) => onChange({ amount: v })} />
      </div>
      {err('amount') && <p className="px-5 pb-2 text-right text-[12px] text-negative">{err('amount')}</p>}
      {row.pay && (
        <div className="flex flex-col gap-3 px-5 pb-3 pl-[52px]">
          <Checkbox checked={row.wh.on} onChange={(v) => setWh({ on: v })} label={t('sales.payment.withholdingToggle')} />
          {row.wh.on && (
            <div className="grid grid-cols-[1.3fr_1fr_1fr_1fr_1fr] gap-3 max-[1100px]:grid-cols-2">
              <Select
                label={t('sales.payment.pphType')}
                value={row.wh.tax_id}
                options={pph.map((x) => ({ value: x.id, label: x.name, hint: formatRate(x.rate, locale) }))}
                onChange={(v) => setWh({ tax_id: v })}
                error={err('withholdings.0.tax_id') ?? err('withholdings.0.kind')}
                placeholder={pph.length ? undefined : t('sales.payment.noPph')}
              />
              <MoneyInput label={t('sales.payment.pphBase')} value={row.wh.base} onChange={(v) => setWh({ base: v })} helper={t('sales.payment.pphBaseHelp')} />
              <MoneyInput label={t('sales.payment.pphAmount')} value={row.wh.amount} onChange={(v) => setWh({ amount: v })} error={err('withholdings.0.amount') ?? err('withholdings')} />
              <TextField label={t('sales.payment.slipNumber')} value={row.wh.slip_number} onChange={(e) => setWh({ slip_number: e.target.value })} />
              <DateInput label={t('sales.payment.slipDate')} value={row.wh.slip_date} onChange={(v) => setWh({ slip_date: v })} />
            </div>
          )}
        </div>
      )}
    </div>
  )
}
