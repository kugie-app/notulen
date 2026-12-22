import { useNavigate } from '@tanstack/react-router'
import { useEffect, useMemo, useRef, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Checkbox, DateInput, PageContent, Select, Switch, Textarea, TextField, TopBar, TotalRow, toCents, useToast } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { useContactOptions } from '../../lib/contacts'
import { today as todayIso } from '../../lib/dates'
import { copyPurchaseLine, sameGap } from '../../lib/copy'
import { useWarehouseOptions } from '../../lib/inventory'
import { useSave } from '../../lib/mutation'
import { addDays, noDiscount, orderDiscountFor, partOfDiscount, purKeys, receiptUnbilled, remainingQty, type Bill, type Discount, type Order, type OrderPart, type Receipt } from '../../lib/purchases'
import { formatRate, useTaxes, type CalcRequest, type Tax, type TaxAmount } from '../../lib/tax'
import { Notice } from '../AuthLayout'
import { DocDiscountField } from '../DocDiscountField'
import { PendingFiles, uploadFiles } from '../PendingFiles'
import { SaveButton } from '../SaveButton'
import { AttachmentsCard } from '../SalesShared'
import { CrumbLink, FieldGroupTitle, PurchasesCrumb, StatusBadge, SupplierPicker, useTaxCalc } from './common'
import { draftFromBillLine, LinesEditor, newDraftLine, toBillLineInput, toCalcLine, usedDraftLines, type DraftLine } from './LinesEditor'
import { errorMessage } from '../../lib/errors'
import { useUnsaved } from '../../lib/unsaved'

interface SlipDraft {
  slip_number: string
  slip_date: string
}

interface BillDraft {
  supplier_id: string | null
  supplier_invoice_number: string
  date: string
  due_date: string
  order_id: string | null
  warehouse_id: string | null
  prices_include_tax: boolean
  transaction_type: string
  transaction_code: string
  tax_invoice_number: string
  tax_invoice_date: string
  ppn_creditable: boolean
  discount: Discount
  memo: string
  lines: DraftLine[]
  slips: Record<string, SlipDraft>
}

function blankBill(): BillDraft {
  const d = todayIso()
  return {
    supplier_id: null,
    supplier_invoice_number: '',
    date: d,
    due_date: addDays(d, 30),
    order_id: null,
    warehouse_id: null,
    prices_include_tax: false,
    transaction_type: '',
    transaction_code: '01',
    tax_invoice_number: '',
    tax_invoice_date: '',
    ppn_creditable: true,
    discount: noDiscount(),
    memo: '',
    lines: [newDraftLine('item')],
    slips: {},
  }
}

function billToDraft(b: Bill, taxes: Map<string, Tax>): BillDraft {
  return {
    supplier_id: b.supplier_id,
    supplier_invoice_number: b.supplier_invoice_number,
    date: b.date.slice(0, 10),
    due_date: (b.due_date ?? '').slice(0, 10),
    order_id: b.order_id,
    warehouse_id: b.warehouse_id,
    prices_include_tax: Boolean(b.prices_include_tax),
    transaction_type: b.transaction_type,
    transaction_code: b.transaction_code || '01',
    tax_invoice_number: b.tax_invoice_number,
    tax_invoice_date: (b.tax_invoice_date ?? '').slice(0, 10),
    ppn_creditable: b.ppn_creditable !== false,
    discount: b.discount ?? noDiscount(),
    memo: b.memo,
    lines: b.lines.length ? b.lines.map((l) => draftFromBillLine(l, taxes)) : [newDraftLine()],
    slips: Object.fromEntries((b.withholdings ?? []).map((w) => [w.tax_id, { slip_number: w.slip_number, slip_date: (w.slip_date ?? '').slice(0, 10) }])),
  }
}

/** A new bill with the same supplier and lines. The supplier's numbers, the dates, slips and links to orders are not copied. */
function copyOf(b: Bill, taxes: Map<string, Tax>): BillDraft {
  const c = billToDraft(b, taxes)
  const date = todayIso()
  return { ...c, date, due_date: sameGap(c.date, c.due_date, date), supplier_invoice_number: '', tax_invoice_number: '', tax_invoice_date: '', order_id: null, slips: {}, lines: c.lines.map(copyPurchaseLine) }
}

/** What a bill for this receipt takes of its order's lines. Base units, because a receipt can be in another unit. */
function receiptParts(r: Receipt, o: Order): OrderPart[] {
  const byId = new Map(o.lines.map((l) => [l.id ?? '', l]))
  return r.lines.flatMap((l) => {
    const line = l.order_line_id ? byId.get(l.order_line_id) : undefined
    if (!line) return []
    const base = l.base_qty_unbilled != null && line.base_qty != null
    return [{ line, part: base ? remainingQty(l.base_qty_unbilled ?? '0', '0') : receiptUnbilled(l), whole: base ? (line.base_qty ?? '0') : line.qty }]
  })
}

/** What a bill for the rest of an order takes of its lines. */
const orderParts = (o: Order): OrderPart[] => o.lines.map((line) => ({ line, part: remainingQty(line.qty, line.qty_billed), whole: line.qty }))

/** Lines of a goods receipt that are not billed yet; price, discount and taxes from the order line when there is one. */
function linesFromReceipt(r: Receipt, o: Order | undefined, taxes: Map<string, Tax>): DraftLine[] {
  const orderLines = new Map((o?.lines ?? []).map((l) => [l.id ?? '', l]))
  return r.lines
    .filter((l) => l.id)
    .map((l): DraftLine => {
      const ol = l.order_line_id ? orderLines.get(l.order_line_id) : undefined
      const fromOrder = ol ? draftFromBillLine({ ...ol, line_type: 'item', asset_category_id: null, asset_name: '', order_line_id: null, receipt_line_id: null, discount: partOfDiscount(ol.discount, receiptUnbilled(l), ol.qty) }, taxes) : newDraftLine('item')
      return {
        ...fromOrder,
        key: crypto.randomUUID(),
        id: undefined,
        line_type: 'item',
        item_id: l.item_id,
        account_id: null,
        receipt_line_id: l.id ?? null,
        order_line_id: l.order_line_id,
        description: l.description,
        qty: receiptUnbilled(l),
        unit_id: l.unit_id,
        unit_price: ol ? ol.unit_price : l.unit_cost,
      }
    })
    .filter((l) => l.qty !== '0')
}

/** Lines of a purchase order that are not billed yet. */
function linesFromOrder(o: Order, taxes: Map<string, Tax>): DraftLine[] {
  return o.lines
    .filter((l) => l.id)
    .map((l) => ({
      ...draftFromBillLine(
        {
          line_type: l.item_id ? 'item' : 'account',
          item_id: l.item_id,
          account_id: l.account_id,
          asset_category_id: null,
          asset_name: '',
          order_line_id: l.id ?? null,
          receipt_line_id: null,
          description: l.description,
          qty: remainingQty(l.qty, l.qty_billed),
          unit_id: l.unit_id,
          unit_price: l.unit_price,
          discount: partOfDiscount(l.discount, remainingQty(l.qty, l.qty_billed), l.qty),
          tax_ids: l.tax_ids,
          tax_group_id: l.tax_group_id,
        },
        taxes,
      ),
    }))
    .filter((l) => l.qty !== '0')
}

/**
 * Bill editor (Paper aV5): supplier, supplier's invoice number and dates on
 * top; lines; on the right the input VAT card (tax invoice number and date,
 * creditable switch) and live totals from the tax engine.
 */
export function BillForm({
  businessId,
  bill,
  receipt,
  order,
  supplierId,
  copyFrom,
}: {
  businessId: string
  bill?: Bill
  /** Start a new bill as a copy of this one */
  copyFrom?: Bill
  receipt?: Receipt
  order?: Order
  supplierId?: string
}) {
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const taxesQ = useTaxes(businessId)
  const taxes = useMemo(() => new Map((taxesQ.data ?? []).map((x) => [x.id, x])), [taxesQ.data])
  const suppliers = useContactOptions(businessId, 'supplier')
  const warehouses = useWarehouseOptions(businessId)
  const [d, setD] = useState<BillDraft>(() => {
    const base = blankBill()
    if (supplierId) base.supplier_id = supplierId
    return base
  })
  const loaded = useRef(false)
  const [files, setFiles] = useState<File[]>([])
  const toast = useToast()
  const unsaved = useUnsaved([d, files.map((f) => f.name)], Boolean(taxesQ.data))

  // Fill the form once the bill (or its source document) and the tax list are in.
  useEffect(() => {
    if (loaded.current || !taxesQ.data) return
    if (bill) {
      setD(billToDraft(bill, taxes))
      loaded.current = true
    } else if (copyFrom) {
      setD(copyOf(copyFrom, taxes))
      loaded.current = true
    } else if (receipt) {
      const lines = linesFromReceipt(receipt, order, taxes)
      setD((x) => ({
        ...x,
        supplier_id: receipt.supplier_id,
        order_id: receipt.order_id,
        warehouse_id: receipt.warehouse_id,
        prices_include_tax: order ? Boolean(order.prices_include_tax) : x.prices_include_tax,
        transaction_code: order?.transaction_code || x.transaction_code,
        discount: order ? orderDiscountFor(order.discount, order.lines, receiptParts(receipt, order)) : x.discount,
        lines: lines.length ? lines : x.lines,
      }))
      loaded.current = true
    } else if (order) {
      setD((x) => ({
        ...x,
        supplier_id: order.supplier_id,
        order_id: order.id,
        warehouse_id: order.warehouse_id,
        prices_include_tax: Boolean(order.prices_include_tax),
        transaction_code: order.transaction_code || x.transaction_code,
        discount: orderDiscountFor(order.discount, order.lines, orderParts(order)),
        lines: linesFromOrder(order, taxes).length ? linesFromOrder(order, taxes) : x.lines,
      }))
      loaded.current = true
    }
  }, [bill, copyFrom, receipt, order, taxes, taxesQ.data])

  // Supplier defaults (terms, tax code, inclusive prices) for new bills.
  const lastSupplier = useRef<string | null>((bill ?? copyFrom)?.supplier_id ?? null)
  useEffect(() => {
    if (!d.supplier_id || d.supplier_id === lastSupplier.current) return
    const c = suppliers.byId.get(d.supplier_id)
    if (!c) return
    lastSupplier.current = d.supplier_id
    if (bill) return
    setD((x) => ({
      ...x,
      due_date: addDays(x.date, c.payment_terms_days || 0),
      prices_include_tax: order ? x.prices_include_tax : c.prices_include_tax,
      transaction_type: c.purchase_transaction_type,
      transaction_code: order?.transaction_code || c.purchase_transaction_code || x.transaction_code,
    }))
  }, [d.supplier_id, suppliers.byId, bill, order])

  const set = (patch: Partial<BillDraft>) => setD((x) => ({ ...x, ...patch }))
  const used = usedDraftLines(d.lines)
  const calcReq: CalcRequest | null = used.length
    ? { date: d.date || todayIso(), prices_include_tax: d.prices_include_tax, transaction_code: d.transaction_code || '01', discount: d.discount, lines: used.map(toCalcLine) }
    : null
  const calc = useTaxCalc(businessId, calcReq)
  const r = calc.data
  const supplier = d.supplier_id ? suppliers.byId.get(d.supplier_id) : undefined
  const needsWarehouse = !d.order_id && used.some((l) => l.line_type === 'item' && !l.receipt_line_id)

  // PPh taxes on the lines, each with its own slip.
  const pphIds = [...new Set(used.map((l) => l.pph).filter(Boolean))]
  const pphAmounts = new Map<string, TaxAmount>((r?.taxes ?? []).filter((x) => x.is_withholding).map((x) => [x.tax_id, x]))

  const save = useSave<{ another: boolean }, Bill>({
    mutationFn: async (_, ctx) => {
      const body = {
        supplier_id: d.supplier_id,
        supplier_invoice_number: d.supplier_invoice_number,
        date: d.date,
        due_date: d.due_date || null,
        order_id: d.order_id,
        warehouse_id: d.warehouse_id || (needsWarehouse ? warehouses.defaultId : null),
        prices_include_tax: d.prices_include_tax,
        transaction_type: d.transaction_type,
        transaction_code: d.transaction_code,
        tax_invoice_number: d.tax_invoice_number,
        tax_invoice_date: d.tax_invoice_date || null,
        ppn_creditable: d.ppn_creditable,
        discount: d.discount,
        memo: d.memo,
        lines: used.map(toBillLineInput),
        withholdings: pphIds.map((id) => ({ tax_id: id, slip_number: d.slips[id]?.slip_number ?? '', slip_date: d.slips[id]?.slip_date || null })),
      }
      if (bill) return api.put<Bill>(biz(businessId, `/purchase-bills/${bill.id}`), body)
      const saved = await api.post<Bill>(biz(businessId, '/purchase-bills'), body, ctx)
      await uploadFiles(businessId, 'purchase_bill', saved.id, files, toast, t)
      return saved
    },
    invalidate: () => [purKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: (b, v) => (v.another ? t('form.savedNumber', { number: b.number }) : t(bill ? 'purchases.bill.updated' : 'purchases.bill.created')),
    onSuccess: (b, v) => {
      unsaved.markSaved()
      if (!v.another) return void navigate({ to: '/b/$businessId/purchases/bills/$billId', params: { businessId, billId: b.id } })
      lastSupplier.current = null
      setFiles([])
      setD((x) => ({ ...blankBill(), date: x.date, due_date: addDays(x.date, 30), warehouse_id: x.warehouse_id }))
    },
  })
  const fe = save.fieldErrors
  const masa = d.tax_invoice_date ? formatDate(d.tax_invoice_date, locale, 'monthYear') : formatDate(d.date, locale, 'monthYear')
  const ppnRate = (r?.taxes ?? []).find((x) => x.kind === 'PPN')?.rate
  const nonZero = (v?: string) => Boolean(v && toCents(v))

  return (
    <>
      {unsaved.dialog}
      <TopBar
        title={
          <PurchasesCrumb
            items={[
              <CrumbLink key="b" to="/b/$businessId/purchases/bills" businessId={businessId} label={t('nav.purchases.bills')} />,
              <span key="n" className="flex items-center gap-2">
                {bill ? bill.number : t('purchases.bill.new')}
                {bill && <StatusBadge status={bill.status} />}
              </span>,
            ]}
          />
        }
        actions={
          <>
            <Button variant="ghost" size="sm" label={t('common.cancel')} onClick={() => window.history.back()} />
            {!bill && !copyFrom && !receipt && !order && !supplierId && (
              <Button variant="ghost" size="sm" label={t('form.saveAnother')} disabled={save.isPending || !d.supplier_id || used.length === 0} onClick={() => save.mutate({ another: true })} />
            )}
            <SaveButton size="sm" label={t('purchases.bill.save')} loading={save.isPending} disabled={!d.supplier_id || used.length === 0} onClick={() => save.mutate({ another: false })} />
          </>
        }
      />
      <PageContent>
        <div className="flex gap-8 py-1 max-[1180px]:flex-col">
          <div className="flex min-w-0 grow flex-col gap-6">
            <div className="flex flex-wrap gap-4">
              <SupplierPicker businessId={businessId} className="min-w-[220px] grow-[2]" value={d.supplier_id} onChange={(v) => set({ supplier_id: v })} error={fe.supplier_id} disabled={Boolean(receipt || order) && !bill} />
              <TextField fieldClassName="min-w-[150px] grow" label={t('purchases.f.supplierInvoice')} value={d.supplier_invoice_number} onChange={(e) => set({ supplier_invoice_number: e.target.value })} error={fe.supplier_invoice_number} />
              <DateInput className="w-[160px] shrink-0" label={t('purchases.f.date')} value={d.date} onChange={(v) => set({ date: v, due_date: supplier && !bill ? addDays(v, supplier.payment_terms_days || 0) : d.due_date })} error={fe.date} />
              <DateInput className="w-[160px] shrink-0" label={t('purchases.f.dueDate')} value={d.due_date} min={d.date} onChange={(v) => set({ due_date: v })} error={fe.due_date} />
            </div>
            {supplier?.is_foreign && (
              <div className="flex flex-col gap-1 rounded-[10px] border border-border bg-canvas p-4">
                <p className="text-[13px] font-medium text-ink">{t('purchases.bill.foreign.title')}</p>
                <p className="text-[13px] text-ink-dim">{t('purchases.bill.foreign.body')}</p>
              </div>
            )}
            <LinesEditor businessId={businessId} mode="bill" lines={d.lines} onChange={(lines) => set({ lines })} results={r?.lines} errors={fe} />
            {fe.lines && <Notice tone="error">{fe.lines}</Notice>}
            {pphIds.length > 0 && (
              <div className="flex flex-col gap-3 rounded-lg border border-border p-5">
                <FieldGroupTitle title={t('purchases.wh.title')} description={t('purchases.wh.sub')} />
                {pphIds.map((id, i) => {
                  const tx = taxes.get(id)
                  const amt = pphAmounts.get(id)
                  const slip = d.slips[id] ?? { slip_number: '', slip_date: '' }
                  const setSlip = (p: Partial<SlipDraft>) => set({ slips: { ...d.slips, [id]: { ...slip, ...p } } })
                  return (
                    <div key={id} className="flex flex-wrap items-end gap-3 border-t border-border pt-3 first-of-type:border-t-0">
                      <div className="flex min-w-[200px] flex-1 flex-col gap-0.5">
                        <p className="text-[13px] font-medium text-ink">
                          {tx?.name ?? id} {tx && <span className="font-normal text-ink-faint">· {formatRate(tx.rate, locale)}</span>}
                        </p>
                        <p className="text-[12px] text-ink-faint">
                          {tx?.pph_object_code ? `${tx.pph_object_code} · ${tx.pph_object_name}` : t('purchases.wh.noObject')}
                        </p>
                        {amt && (
                          <p className="text-[12px] text-ink-dim">
                            {t('purchases.wh.base')} <Amount value={amt.base} /> · {t('purchases.wh.amount')} <Amount value={amt.amount} />
                          </p>
                        )}
                      </div>
                      <TextField fieldClassName="w-[200px]" label={t('purchases.wh.slipNumber')} value={slip.slip_number} onChange={(e) => setSlip({ slip_number: e.target.value })} error={fe[`withholdings.${i}.slip_number`]} />
                      <DateInput className="w-[160px]" label={t('purchases.wh.slipDate')} value={slip.slip_date} onChange={(v) => setSlip({ slip_date: v })} error={fe[`withholdings.${i}.slip_date`]} />
                    </div>
                  )
                })}
              </div>
            )}
            <div className="flex flex-wrap items-start gap-4">
              {needsWarehouse && (
                <Select className="w-[220px]" label={t('purchases.f.warehouse')} value={d.warehouse_id ?? warehouses.defaultId ?? ''} onChange={(v) => set({ warehouse_id: v })} options={warehouses.options} error={fe.warehouse_id} />
              )}
              <Checkbox className="mt-7" checked={d.prices_include_tax} onChange={(v) => set({ prices_include_tax: v })} label={t('purchases.f.pricesIncludeTax')} />
            </div>
            <Textarea label={t('purchases.f.memo')} value={d.memo} onChange={(e) => set({ memo: e.target.value })} rows={2} />
            {bill ? <AttachmentsCard businessId={businessId} entity="purchase_bill" entityId={bill.id} canEdit /> : <PendingFiles files={files} onChange={setFiles} />}
          </div>

          <div className="flex w-[340px] shrink-0 flex-col gap-4 max-[1180px]:w-full">
            <div className="flex flex-col gap-4 rounded-lg border border-border p-5">
              <FieldGroupTitle title={t('purchases.vat.title')} description={t('purchases.vat.sub')} />
              <TextField
                label={t('purchases.vat.number')}
                inputMode="numeric"
                className="font-mono"
                placeholder="010.000-26.00000000"
                value={d.tax_invoice_number}
                onChange={(e) => set({ tax_invoice_number: e.target.value })}
                error={fe.tax_invoice_number}
              />
              <div className="flex gap-3">
                <DateInput className="min-w-0 flex-1" label={t('purchases.vat.date')} value={d.tax_invoice_date} onChange={(v) => set({ tax_invoice_date: v })} error={fe.tax_invoice_date} />
                <TextField fieldClassName="min-w-0 flex-1" label={t('purchases.vat.period')} value={masa} readOnly tabIndex={-1} />
              </div>
              <div className="flex items-center justify-between gap-3">
                <div className="flex flex-col gap-0.5">
                  <p className="text-[13px] font-medium text-ink">{t('purchases.vat.creditable')}</p>
                  <p className="text-[12px] text-ink-faint">{d.ppn_creditable ? t('purchases.vat.creditable.yes', { month: masa }) : t('purchases.vat.creditable.no')}</p>
                </div>
                <Switch checked={d.ppn_creditable} onChange={(v) => set({ ppn_creditable: v })} label={t('purchases.vat.creditable')} />
              </div>
            </div>
            <div className="flex flex-col gap-[10px] rounded-lg bg-canvas p-5">
              <DocDiscountField label={t('purchases.f.docDiscount')} value={d.discount} onChange={(discount) => set({ discount })} error={fe.discount} />
              <div className="my-1 h-px bg-border" />
              {calc.isError && <p className="text-[12px] text-negative">{t('purchases.calc.failed')}</p>}
              <TotalRow label={t('purchases.tot.subtotal')} value={<Amount value={r?.subtotal ?? '0'} symbol={false} />} />
              {nonZero(r?.discount) && <TotalRow label={t('purchases.tot.discount')} value={<Amount value={`-${r?.discount ?? '0'}`} symbol={false} />} />}
              {r && r.other_dpp !== r.dpp && nonZero(r.other_dpp) && <TotalRow label={t('purchases.tot.otherDpp')} hint="11/12" value={<Amount value={r.other_dpp} symbol={false} />} />}
              <TotalRow label={t('purchases.tot.ppn')} hint={ppnRate ? t('purchases.tot.ppnHint', { rate: formatRate(ppnRate, locale) }) : undefined} value={<Amount value={r?.ppn ?? '0'} symbol={false} />} />
              {nonZero(r?.ppnbm) && <TotalRow label={t('purchases.tot.ppnbm')} value={<Amount value={r?.ppnbm ?? '0'} symbol={false} />} />}
              <TotalRow emphasis label={t('purchases.tot.total')} value={<Amount value={r?.total ?? '0'} />} />
              {nonZero(r?.withholding) && (
                <>
                  <TotalRow label={t('purchases.tot.withholding')} value={<Amount value={`-${r?.withholding ?? '0'}`} symbol={false} />} />
                  <TotalRow label={t('purchases.tot.amountDue')} value={<Amount value={r?.amount_due ?? '0'} />} />
                </>
              )}
              {r?.ppn_not_collected && <p className="text-[12px] text-ink-faint">{t('purchases.tot.notCollected')}</p>}
            </div>
            {save.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
          </div>
        </div>
      </PageContent>
    </>
  )
}
