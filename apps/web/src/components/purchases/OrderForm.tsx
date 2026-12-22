import { useNavigate } from '@tanstack/react-router'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Checkbox, DateInput, PageContent, Select, Textarea, TextField, TopBar, TotalRow, toCents } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { useContactOptions } from '../../lib/contacts'
import { copyPurchaseLine, sameGap } from '../../lib/copy'
import { today } from '../../lib/dates'
import { useWarehouseOptions } from '../../lib/inventory'
import { useSave } from '../../lib/mutation'
import { noDiscount, purKeys, type Discount, type Order } from '../../lib/purchases'
import { formatRate, useTaxes, type CalcRequest } from '../../lib/tax'
import { Notice } from '../AuthLayout'
import { DocDiscountField } from '../DocDiscountField'
import { SaveButton } from '../SaveButton'
import { CrumbLink, PurchasesCrumb, StatusBadge, SupplierPicker, useTaxCalc } from './common'
import { draftFromOrderLine, LinesEditor, newDraftLine, toCalcLine, toOrderLineInput, usedDraftLines, type DraftLine } from './LinesEditor'
import { errorMessage } from '../../lib/errors'
import { useUnsaved } from '../../lib/unsaved'

interface OrderDraft {
  supplier_id: string | null
  date: string
  expected_date: string
  supplier_ref: string
  warehouse_id: string | null
  prices_include_tax: boolean
  transaction_code: string
  discount: Discount
  memo: string
  lines: DraftLine[]
}

/** Create or edit a purchase order: supplier, dates, lines and live totals. */
export function OrderForm({
  businessId,
  order,
  copyFrom,
  supplierId,
}: {
  businessId: string
  order?: Order
  /** Start a new order as a copy of this one */
  copyFrom?: Order
  /** Start a new order for this supplier */
  supplierId?: string
}) {
  const source = order ?? copyFrom
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const taxesQ = useTaxes(businessId)
  const taxes = useMemo(() => new Map((taxesQ.data ?? []).map((x) => [x.id, x])), [taxesQ.data])
  const suppliers = useContactOptions(businessId, 'supplier')
  const warehouses = useWarehouseOptions(businessId)
  const [d, setD] = useState<OrderDraft>(() => ({
    supplier_id: source?.supplier_id ?? supplierId ?? null,
    date: order?.date.slice(0, 10) ?? today(),
    expected_date: order ? (order.expected_date?.slice(0, 10) ?? '') : copyFrom ? sameGap(copyFrom.date.slice(0, 10), copyFrom.expected_date?.slice(0, 10) ?? '', today()) : '',
    supplier_ref: order?.supplier_ref ?? '',
    warehouse_id: source?.warehouse_id ?? null,
    prices_include_tax: Boolean(source?.prices_include_tax),
    transaction_code: source?.transaction_code || '01',
    discount: source?.discount ?? noDiscount(),
    memo: source?.memo ?? '',
    lines: [newDraftLine('item')],
  }))
  const unsaved = useUnsaved(d, Boolean(taxesQ.data))
  const loaded = useRef(!source)
  useEffect(() => {
    if (loaded.current || !source || !taxesQ.data) return
    loaded.current = true
    const lines = source.lines.map((l) => draftFromOrderLine(l, taxes))
    setD((x) => ({ ...x, lines: lines.length ? (order ? lines : lines.map(copyPurchaseLine)) : x.lines }))
  }, [source, order, taxes, taxesQ.data])
  const lastSupplier = useRef<string | null>(source?.supplier_id ?? null)
  useEffect(() => {
    if (!d.supplier_id || d.supplier_id === lastSupplier.current) return
    const c = suppliers.byId.get(d.supplier_id)
    if (!c) return
    lastSupplier.current = d.supplier_id
    setD((x) => ({ ...x, prices_include_tax: c.prices_include_tax, transaction_code: c.purchase_transaction_code || x.transaction_code }))
  }, [d.supplier_id, suppliers.byId])

  const set = (p: Partial<OrderDraft>) => setD((x) => ({ ...x, ...p }))
  const used = usedDraftLines(d.lines)
  const req: CalcRequest | null = used.length ? { date: d.date || today(), prices_include_tax: d.prices_include_tax, transaction_code: d.transaction_code, discount: d.discount, lines: used.map(toCalcLine) } : null
  const calc = useTaxCalc(businessId, req)
  const r = calc.data
  const ppnTax = (r?.taxes ?? []).find((x) => x.kind === 'PPN')

  const save = useSave<{ another: boolean }, Order>({
    mutationFn: (_, ctx) => {
      const body = {
        supplier_id: d.supplier_id,
        date: d.date,
        expected_date: d.expected_date || null,
        supplier_ref: d.supplier_ref,
        warehouse_id: d.warehouse_id || warehouses.defaultId,
        prices_include_tax: d.prices_include_tax,
        transaction_code: d.transaction_code,
        discount: d.discount,
        memo: d.memo,
        lines: used.map(toOrderLineInput),
      }
      return order ? api.put<Order>(biz(businessId, `/purchase-orders/${order.id}`), body) : api.post<Order>(biz(businessId, '/purchase-orders'), body, ctx)
    },
    invalidate: () => [purKeys.all(businessId)],
    success: (o, v) => (v.another ? t('form.savedNumber', { number: o.number }) : t(order ? 'purchases.order.updated' : 'purchases.order.created')),
    onSuccess: (o, v) => {
      unsaved.markSaved()
      if (!v.another) return void navigate({ to: '/b/$businessId/purchases/orders/$orderId', params: { businessId, orderId: o.id } })
      lastSupplier.current = null
      setD((x) => ({ supplier_id: null, date: x.date, expected_date: '', supplier_ref: '', warehouse_id: x.warehouse_id, prices_include_tax: false, transaction_code: '01', discount: noDiscount(), memo: '', lines: [newDraftLine('item')] }))
    },
  })
  const fe = save.fieldErrors
  return (
    <>
      {unsaved.dialog}
      <TopBar
        title={
          <PurchasesCrumb
            items={[
              <CrumbLink key="o" to="/b/$businessId/purchases/orders" businessId={businessId} label={t('nav.purchases.orders')} />,
              <span key="n" className="flex items-center gap-2">
                {order ? order.number : t('purchases.orders.new')}
                {order && <StatusBadge status={order.status} />}
              </span>,
            ]}
          />
        }
        actions={
          <>
            <Button variant="ghost" size="sm" label={t('common.cancel')} onClick={() => window.history.back()} />
            {!source && !supplierId && (
              <Button variant="ghost" size="sm" label={t('form.saveAnother')} disabled={save.isPending || !d.supplier_id || used.length === 0} onClick={() => save.mutate({ another: true })} />
            )}
            <SaveButton size="sm" label={t('purchases.order.save')} loading={save.isPending} disabled={!d.supplier_id || used.length === 0} onClick={() => save.mutate({ another: false })} />
          </>
        }
      />
      <PageContent>
        <div className="flex gap-8 max-[1180px]:flex-col">
          <div className="flex min-w-0 grow flex-col gap-6">
            <div className="flex flex-wrap gap-4">
              <SupplierPicker businessId={businessId} className="min-w-[220px] flex-[2]" value={d.supplier_id} onChange={(v) => set({ supplier_id: v })} error={fe.supplier_id} />
              <TextField fieldClassName="min-w-[150px] flex-1" label={t('purchases.f.supplierRef')} value={d.supplier_ref} onChange={(e) => set({ supplier_ref: e.target.value })} />
              <DateInput className="w-[160px]" label={t('purchases.f.date')} value={d.date} onChange={(v) => set({ date: v })} error={fe.date} />
              <DateInput className="w-[160px]" label={t('purchases.f.expected')} value={d.expected_date} min={d.date} onChange={(v) => set({ expected_date: v })} error={fe.expected_date} />
            </div>
            <LinesEditor businessId={businessId} mode="order" lines={d.lines} onChange={(lines) => set({ lines })} results={r?.lines} errors={fe} />
            {fe.lines && <Notice tone="error">{fe.lines}</Notice>}
            <div className="flex flex-wrap items-start gap-4">
              <Select className="w-[220px]" label={t('purchases.f.warehouse')} value={d.warehouse_id ?? warehouses.defaultId ?? ''} onChange={(v) => set({ warehouse_id: v })} options={warehouses.options} error={fe.warehouse_id} />
              <Checkbox className="mt-7" checked={d.prices_include_tax} onChange={(v) => set({ prices_include_tax: v })} label={t('purchases.f.pricesIncludeTax')} />
            </div>
            <Textarea label={t('purchases.f.memo')} value={d.memo} onChange={(e) => set({ memo: e.target.value })} rows={2} />
          </div>
          <div className="flex w-[340px] shrink-0 flex-col gap-4 max-[1180px]:w-full">
            <div className="flex flex-col gap-[10px] rounded-lg bg-canvas p-5">
              <DocDiscountField label={t('purchases.f.docDiscount')} value={d.discount} onChange={(discount) => set({ discount })} error={fe.discount} />
              <div className="my-1 h-px bg-border" />
              {calc.isError && <p className="text-[12px] text-negative">{t('purchases.calc.failed')}</p>}
              <TotalRow label={t('purchases.tot.subtotal')} value={<Amount value={r?.subtotal ?? '0'} symbol={false} />} />
              {r && toCents(r.discount) ? <TotalRow label={t('purchases.tot.discount')} value={<Amount value={`-${r.discount}`} symbol={false} />} /> : null}
              <TotalRow label={t('purchases.tot.ppn')} hint={ppnTax ? t('purchases.tot.ppnHint', { rate: formatRate(ppnTax.rate, locale) }) : undefined} value={<Amount value={r?.ppn ?? '0'} symbol={false} />} />
              <TotalRow emphasis label={t('purchases.tot.orderTotal')} value={<Amount value={r?.total ?? '0'} />} />
            </div>
            {save.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
          </div>
        </div>
      </PageContent>
    </>
  )
}
