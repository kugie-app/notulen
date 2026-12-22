import { useEffect, useMemo, useRef, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useLocale, useT } from '@notulen/i18n'
import {
  Breadcrumb,
  Button,
  DateInput,
  ErrorText,
  MoneyInput,
  PageContent,
  SegmentedControl,
  Select,
  Textarea,
  TextField,
  TopBar,
} from '@notulen/ui'
import { api, biz } from '../lib/api'
import { formatTaxNumber, type Contact } from '../lib/contacts'
import { today } from '../lib/dates'
import { copySalesLine, sameGap } from '../lib/copy'
import { useWarehouseOptions } from '../lib/inventory'
import { useSave } from '../lib/mutation'
import { useBusiness } from '../lib/queries'
import {
  addDays,
  calcRequest,
  daysBetween,
  lineFromSaved,
  linesForApi,
  newLine,
  salesKeys,
  type EditorLine,
  type Invoice,
  type Order,
  type Quote,
} from '../lib/sales'
import { useTransactionCodes, type CalcDiscount } from '../lib/tax'
import { useUnsaved } from '../lib/unsaved'
import { ContactPicker } from './create/ContactPicker'
import { QtyInput } from './InventoryLines'
import { InvoiceStatusBadge, useCustomerOptions } from './SalesShared'
import { SalesLinesEditor } from './SalesLines'
import { CalcStatus, figuresFromCalc, TotalsBlock, useLiveCalc } from './SalesTotals'

export type PricedKind = 'quote' | 'order' | 'invoice'

const paths: Record<PricedKind, string> = { quote: '/sales/quotes', order: '/sales/orders', invoice: '/sales/invoices' }

interface Draft {
  contact_id: string | null
  date: string
  /** due_date (invoice), expiry_date (quote), expected_date (order) */
  date2: string
  reference: string
  notes: string
  terms: string
  prices_include_tax: boolean
  transaction_code: string
  transaction_type: string
  discountMode: 'percent' | 'amount'
  discount: CalcDiscount
  faktur_number: string
  faktur_date: string
  warehouse_id: string | null
  lines: EditorLine[]
}

type AnyDoc = Quote | Order | Invoice

function second(kind: PricedKind, d: AnyDoc): string {
  if (kind === 'invoice') return (d as Invoice).due_date?.slice(0, 10) ?? ''
  if (kind === 'quote') return (d as Quote).expiry_date?.slice(0, 10) ?? ''
  return (d as Order).expected_date?.slice(0, 10) ?? ''
}

function fromDoc(kind: PricedKind, d: AnyDoc): Draft {
  const inv = kind === 'invoice' ? (d as Invoice) : null
  const pct = d.discount?.percent ?? '0'
  return {
    contact_id: d.contact_id,
    date: d.date.slice(0, 10),
    date2: second(kind, d),
    reference: d.reference,
    notes: d.notes,
    terms: d.terms,
    prices_include_tax: Boolean(d.prices_include_tax),
    transaction_code: d.transaction_code,
    transaction_type: d.transaction_type,
    discountMode: (Number(pct) || 0) > 0 ? 'percent' : 'amount',
    discount: { percent: pct, amount: d.discount?.amount ?? '0' },
    faktur_number: inv?.faktur_number ?? '',
    faktur_date: inv?.faktur_date?.slice(0, 10) ?? '',
    warehouse_id: d.warehouse_id,
    lines: (d.lines ?? []).map(lineFromSaved),
  }
}

function blank(termsDays: number): Draft {
  const d = today()
  return {
    contact_id: null,
    date: d,
    date2: addDays(d, termsDays),
    reference: '',
    notes: '',
    terms: '',
    prices_include_tax: false,
    transaction_code: '04',
    transaction_type: '',
    discountMode: 'percent',
    discount: { percent: '0', amount: '0' },
    faktur_number: '',
    faktur_date: '',
    warehouse_id: null,
    lines: [newLine()],
  }
}

/** A new document with the same customer, lines and terms. Numbers, dates and links to other documents are not copied. */
function copyOf(kind: PricedKind, d: AnyDoc): Draft {
  const c = fromDoc(kind, d)
  const date = today()
  return { ...c, date, date2: sameGap(c.date, c.date2, date), reference: '', faktur_number: '', faktur_date: '', lines: c.lines.length ? c.lines.map(copySalesLine) : [newLine()] }
}

/** One line under the customer picker: tax id and address (Paper S2). */
function customerLine(c: Contact | undefined): string {
  if (!c) return ''
  const id = c.tax_id_number ? `${c.tax_id_type} ${formatTaxNumber(c.tax_id_number)}` : ''
  const addr = [c.billing_address, c.billing_city].filter(Boolean).join(', ')
  return [id, addr].filter(Boolean).join(' · ')
}

/**
 * Create and edit for quotes, orders and invoices. Totals are previewed with
 * POST /tax/calculate on exactly what will be saved, so the figures match
 * what the server posts.
 */
export function SalesDocEditor({
  businessId,
  kind,
  doc,
  copyFrom,
  contactId,
  onSaved,
}: {
  businessId: string
  kind: PricedKind
  /** The document to edit; none for a new one */
  doc?: AnyDoc
  /** Start a new document as a copy of this one */
  copyFrom?: AnyDoc
  /** Start a new document for this customer */
  contactId?: string
  onSaved: (id: string) => void
}) {
  const t = useT()
  const { locale } = useLocale()
  const business = useBusiness(businessId).data
  const termsDays = Number(business?.invoice_settings?.terms_days ?? 30) || 0
  const blankDays = kind === 'invoice' ? termsDays : kind === 'quote' ? 14 : 7
  const [d, setD] = useState<Draft>(() => (doc ? fromDoc(kind, doc) : copyFrom ? copyOf(kind, copyFrom) : { ...blank(blankDays), contact_id: contactId ?? null }))
  const unsaved = useUnsaved(d)
  const set = (patch: Partial<Draft>) => setD((x) => ({ ...x, ...patch }))
  const customers = useCustomerOptions(businessId)
  const contact = d.contact_id ? customers.byId.get(d.contact_id) : undefined
  const codes = useTransactionCodes(businessId)
  const warehouses = useWarehouseOptions(businessId)
  const inv = kind === 'invoice' ? (doc as Invoice | undefined) : undefined
  const state = inv?.state ?? (doc ? 'posted' : 'new')

  const req = useMemo(() => calcRequest(d, d.lines), [d])
  const calc = useLiveCalc(businessId, req)

  const codeOptions = useMemo(
    () => (codes.data?.codes ?? []).map((c) => ({ value: c.code, label: `${c.code} · ${locale === 'en' ? c.label_en : c.label}` })),
    [codes.data, locale],
  )
  const codeInfo = codes.data?.codes.find((c) => c.code === d.transaction_code)

  const pickCustomer = (id: string | null, c?: Contact) => {
    if (!c) return set({ contact_id: id })
    set({
      contact_id: id,
      prices_include_tax: c.prices_include_tax,
      transaction_code: c.sales_transaction_code || d.transaction_code,
      transaction_type: c.sales_transaction_type,
      ...(kind === 'invoice' ? { date2: addDays(d.date, c.payment_terms_days || termsDays) } : {}),
    })
  }

  // A customer given by the page we came from gets the same defaults as one picked by hand.
  const prefill = useRef(contactId)
  const given = contactId ? customers.byId.get(contactId) : undefined
  useEffect(() => {
    if (!given || prefill.current !== given.id) return
    prefill.current = undefined
    if (d.contact_id === given.id) pickCustomer(given.id, given)
  })

  const body = (draft: boolean) => {
    const base = {
      contact_id: d.contact_id,
      date: d.date,
      reference: d.reference,
      notes: d.notes,
      terms: d.terms,
      warehouse_id: d.warehouse_id,
      prices_include_tax: d.prices_include_tax,
      transaction_code: d.transaction_code,
      transaction_type: d.transaction_type,
      discount: { percent: d.discount.percent || '0', amount: d.discount.amount || '0' },
      lines: linesForApi(d.lines),
    }
    if (kind === 'quote') return { ...base, expiry_date: d.date2 || null }
    if (kind === 'order') return { ...base, expected_date: d.date2 || null, quote_id: (doc as Order | undefined)?.quote_id ?? null }
    const days = d.date2 ? Math.max(0, daysBetween(d.date, d.date2)) : null
    return {
      ...base,
      due_date: d.date2 || null,
      payment_terms_days: days,
      order_id: inv?.order_id ?? null,
      delivery_id: inv?.delivery_id ?? null,
      faktur_number: d.faktur_number,
      faktur_date: d.faktur_date || null,
      faktur_status: inv?.faktur_status ?? 'none',
      draft,
    }
  }

  const save = useSave({
    mutationFn: async (v: { draft: boolean; post: boolean; another?: boolean }, ctx) => {
      const b = body(v.draft)
      const saved = doc
        ? await api.put<AnyDoc>(biz(businessId, `${paths[kind]}/${doc.id}`), b)
        : await api.post<AnyDoc>(biz(businessId, paths[kind]), b, ctx)
      if (v.post && kind === 'invoice' && (saved as Invoice).state === 'draft') {
        return api.post<AnyDoc>(biz(businessId, `${paths[kind]}/${saved.id}/post`), {}, { idempotencyKey: `${ctx.idempotencyKey}-post` })
      }
      return saved
    },
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: (r, v) => (v.another ? t('form.savedNumber', { number: r.number }) : t(kind === 'invoice' ? 'sales.invoice.saved' : kind === 'quote' ? 'sales.quote.saved' : 'sales.order.saved')),
    onSuccess: (r, v) => {
      unsaved.markSaved()
      if (!v.another) return onSaved(r.id)
      setD((x) => ({ ...blank(blankDays), date: x.date, date2: addDays(x.date, blankDays), warehouse_id: x.warehouse_id }))
    },
  })
  const fe = save.fieldErrors

  const listTo = kind === 'invoice' ? '/b/$businessId/sales/invoices' : kind === 'quote' ? '/b/$businessId/sales/quotes' : '/b/$businessId/sales/orders'
  const title = t(kind === 'invoice' ? 'sales.invoices' : kind === 'quote' ? 'sales.quotes' : 'sales.orders')
  const newTitle = t(kind === 'invoice' ? 'sales.invoice.new' : kind === 'quote' ? 'sales.quote.new' : 'sales.order.new')
  const date2Label = t(kind === 'invoice' ? 'sales.field.dueDate' : kind === 'quote' ? 'sales.field.expiryDate' : 'sales.field.expectedDate')

  return (
    <>
      {unsaved.dialog}
      <TopBar
        title={
          <div className="flex items-center gap-3">
            <Breadcrumb
              items={[
                <Link key="l" to={listTo} params={{ businessId }} className="hover:text-ink">
                  {title}
                </Link>,
                <span key="n" className={doc ? 'font-mono' : ''}>
                  {doc ? doc.number : newTitle}
                </span>,
              ]}
            />
            {inv && <InvoiceStatusBadge status={inv.status} />}
          </div>
        }
        actions={
          <>
            {!doc && !copyFrom && !contactId && (
              <Button variant="ghost" size="sm" label={t(kind === 'invoice' ? 'form.issueAnother' : 'form.saveAnother')} disabled={save.isPending} onClick={() => save.mutate({ draft: false, post: true, another: true })} />
            )}
            {kind === 'invoice' && state !== 'posted' && (
              <Button variant="secondary" size="sm" label={t('sales.saveDraft')} loading={save.isPending} onClick={() => save.mutate({ draft: true, post: false })} />
            )}
            <Button
              size="sm"
              label={kind === 'invoice' ? (state === 'posted' ? t('common.save') : t('sales.invoice.post')) : t('common.save')}
              loading={save.isPending}
              onClick={() => save.mutate({ draft: false, post: true })}
            />
          </>
        }
      />
      <PageContent>
        <div className="grid grid-cols-[minmax(0,1fr)_340px] gap-8 max-[1180px]:grid-cols-1">
          <div className="flex min-w-0 flex-col gap-6">
            <div className="grid grid-cols-[minmax(0,1.6fr)_1fr_1fr] gap-4 max-[900px]:grid-cols-1">
              <ContactPicker
                businessId={businessId}
                kind="customer"
                label={t('sales.field.customer')}
                value={d.contact_id}
                onChange={pickCustomer}
                placeholder={t('sales.field.customerPlaceholder')}
                error={fe.contact_id}
                helper={customerLine(contact) || undefined}
              />
              <DateInput
                label={t(kind === 'quote' ? 'sales.field.quoteDate' : kind === 'order' ? 'sales.field.orderDate' : 'sales.field.invoiceDate')}
                value={d.date}
                error={fe.date}
                onChange={(v) => set({ date: v, ...(kind === 'invoice' && d.date && d.date2 ? { date2: addDays(v, Math.max(0, daysBetween(d.date, d.date2))) } : {}) })}
              />
              <DateInput
                label={date2Label}
                value={d.date2}
                min={d.date}
                error={fe.due_date ?? fe.expiry_date ?? fe.expected_date}
                helper={kind === 'invoice' && d.date && d.date2 ? t('sales.field.termsDays', { n: Math.max(0, daysBetween(d.date, d.date2)) }) : undefined}
                onChange={(v) => set({ date2: v })}
              />
            </div>

            <SalesLinesEditor businessId={businessId} lines={d.lines} onChange={(lines) => set({ lines })} results={calc.result?.lines} errors={fe} />

            <div className="grid grid-cols-2 gap-4 max-[900px]:grid-cols-1">
              <Textarea label={t('sales.field.notes')} value={d.notes} rows={3} onChange={(e) => set({ notes: e.target.value })} placeholder={t('sales.field.notesPlaceholder')} />
              <Textarea label={t('sales.field.terms')} value={d.terms} rows={3} onChange={(e) => set({ terms: e.target.value })} />
            </div>
          </div>

          <div className="flex flex-col gap-4">
            <section className="flex flex-col gap-4 rounded-[12px] border border-border bg-surface p-5">
              <div className="flex items-center justify-between">
                <p className="text-[14px] font-semibold text-ink">{t('sales.taxInvoice')}</p>
              </div>
              <Select
                label={t('sales.field.transactionCode')}
                value={d.transaction_code}
                options={codeOptions}
                onChange={(v) => set({ transaction_code: v })}
                error={fe.transaction_code}
                helper={codeInfo?.uses_other_base ? t('sales.field.code04Help') : codeInfo?.ppn_not_collected ? t('sales.field.notCollectedHelp') : undefined}
              />
              <div className="flex flex-col gap-1.5">
                <p className="text-[13px] font-medium text-ink">{t('sales.field.prices')}</p>
                <SegmentedControl
                  size="sm"
                  value={d.prices_include_tax ? 'incl' : 'excl'}
                  onChange={(v) => set({ prices_include_tax: v === 'incl' })}
                  options={[
                    { value: 'excl', label: t('sales.field.pricesExcl') },
                    { value: 'incl', label: t('sales.field.pricesIncl') },
                  ]}
                />
              </div>
              {kind === 'invoice' && state !== 'posted' && (
                <>
                  <TextField
                    label={t('sales.field.fakturNumber')}
                    value={d.faktur_number}
                    numeric
                    className="text-left"
                    placeholder={t('sales.field.fakturNumberPlaceholder')}
                    error={fe.faktur_number}
                    onChange={(e) => set({ faktur_number: e.target.value })}
                  />
                  {d.faktur_number && <DateInput label={t('sales.field.fakturDate')} value={d.faktur_date} onChange={(v) => set({ faktur_date: v })} />}
                </>
              )}
              {warehouses.options.length > 1 && (
                <Select label={t('sales.field.warehouse')} value={d.warehouse_id ?? ''} options={[{ value: '', label: t('sales.field.warehouseDefault') }, ...warehouses.options]} onChange={(v) => set({ warehouse_id: v || null })} />
              )}
              <TextField label={t('sales.field.reference')} value={d.reference} onChange={(e) => set({ reference: e.target.value })} />
            </section>

            <section className="flex flex-col gap-3 rounded-[12px] bg-canvas p-5">
              <div className="flex items-end gap-2">
                <SegmentedControl
                  size="sm"
                  aria-label={t('sales.field.docDiscount')}
                  value={d.discountMode}
                  onChange={(m) => set({ discountMode: m, discount: { percent: '0', amount: '0' } })}
                  options={[
                    { value: 'percent', label: '%' },
                    { value: 'amount', label: 'Rp' },
                  ]}
                />
                <div className="flex-1">
                  {d.discountMode === 'percent' ? (
                    <QtyInput
                      label={t('sales.field.docDiscount')}
                      value={d.discount.percent === '0' ? '' : d.discount.percent}
                      suffix="%"
                      onChange={(v) => set({ discount: { percent: v || '0', amount: '0' } })}
                    />
                  ) : (
                    <MoneyInput label={t('sales.field.docDiscount')} value={d.discount.amount === '0' ? '' : d.discount.amount} onChange={(v) => set({ discount: { percent: '0', amount: v || '0' } })} />
                  )}
                </div>
              </div>
              {fe.discount && <ErrorText>{fe.discount}</ErrorText>}
              <div className="my-1 h-px bg-border" />
              <TotalsBlock totals={calc.result ? figuresFromCalc(calc.result) : null} code={d.transaction_code} stale={calc.stale} />
              <CalcStatus stale={false} error={calc.error} />
              {calc.result?.ppn_not_collected && <p className="text-[12px] text-ink-faint">{t('sales.totals.notCollected')}</p>}
              {kind === 'quote' && <p className="text-[12px] leading-4 text-ink-faint">{t('sales.quote.notPosted')}</p>}
            </section>
            {kind === 'invoice' && state === 'posted' && (
              <p className="text-[12px] leading-4 text-ink-dim">{t('sales.invoice.repostNote')}</p>
            )}
          </div>
        </div>
      </PageContent>
    </>
  )
}
