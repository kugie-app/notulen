import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, cx, DateInput, MoneyInput, PageContent, Select, Textarea, TextField, TopBar } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { today } from '../../lib/dates'
import { useItemOptions, useUnits, useWarehouseOptions } from '../../lib/inventory'
import { useSave } from '../../lib/mutation'
import { useUnsaved } from '../../lib/unsaved'
import { purKeys, remainingQty, type Order, type Receipt } from '../../lib/purchases'
import { ItemPicker } from '../create/ItemPicker'
import { Notice } from '../AuthLayout'
import { QtyInput } from '../InventoryLines'
import { CrumbLink, PurchasesCrumb, SupplierPicker } from './common'
import { errorMessage } from '../../lib/errors'
import { LINE, useNextLine } from '../../lib/keys'
import { SaveButton } from '../SaveButton'

interface RLine {
  key: string
  order_line_id: string | null
  item_id: string | null
  description: string
  qty: string
  /** Ordered and not yet received, for lines from an order */
  open?: string
  unit_cost: string
  unit_id: string | null
}

const blank = (): RLine => ({ key: crypto.randomUUID(), order_line_id: null, item_id: null, description: '', qty: '', unit_cost: '', unit_id: null })

function fromOrder(o: Order): RLine[] {
  return o.lines
    .filter((l) => l.item_id && l.id)
    .map((l) => {
      const open = remainingQty(l.qty, l.qty_received)
      return { key: crypto.randomUUID(), order_line_id: l.id ?? null, item_id: l.item_id, description: l.description, qty: open, open, unit_cost: '', unit_id: l.unit_id }
    })
    .filter((l) => l.open !== '0')
}

/** Goods receipt: what arrived, into which warehouse. From an order or direct. */
export function ReceiptForm({ businessId, order }: { businessId: string; order?: Order }) {
  const t = useT()
  const navigate = useNavigate()
  const items = useItemOptions(businessId, true)
  const units = useUnits(businessId)
  const warehouses = useWarehouseOptions(businessId)
  const [supplier, setSupplier] = useState<string | null>(order?.supplier_id ?? null)
  const [date, setDate] = useState(today())
  const [warehouse, setWarehouse] = useState<string>(order?.warehouse_id ?? '')
  const [ref, setRef] = useState('')
  const [memo, setMemo] = useState('')
  const [lines, setLines] = useState<RLine[]>(() => (order ? fromOrder(order) : [blank()]))
  const unsaved = useUnsaved([supplier, date, warehouse, ref, memo, lines])
  const used = lines.filter((l) => l.item_id && l.qty !== '' && Number(l.qty) > 0)
  const unitCode = new Map((units.data ?? []).map((u) => [u.id, u.code]))
  const set = (i: number, p: Partial<RLine>) => setLines((ls) => ls.map((l, j) => (j === i ? { ...l, ...p } : l)))

  const save = useSave<void, Receipt>({
    mutationFn: (_: void, ctx) =>
      api.post<Receipt>(
        biz(businessId, '/goods-receipts'),
        {
          date,
          supplier_id: supplier,
          order_id: order?.id ?? null,
          warehouse_id: warehouse || warehouses.defaultId,
          supplier_ref: ref,
          memo,
          lines: used.map((l) => ({ order_line_id: l.order_line_id, item_id: l.item_id, description: l.description, qty: l.qty, unit_id: l.unit_id, unit_cost: l.unit_cost || '0' })),
        },
        ctx,
      ),
    invalidate: () => [purKeys.all(businessId), ['biz', businessId, 'ledger'], ['biz', businessId, 'inventory']],
    success: 'purchases.receipt.created',
    onSuccess: (r) => {
      unsaved.markSaved()
      void navigate({ to: '/b/$businessId/purchases/receipts/$receiptId', params: { businessId, receiptId: r.id } })
    },
  })
  const fe = save.fieldErrors
  const head = 'font-sans text-[12px] text-ink-faint'
  const add = () => setLines((ls) => [...ls, blank()])
  const onKeyDown = useNextLine(lines.length, order ? undefined : add)
  return (
    <>
      {unsaved.dialog}
      <TopBar
        title={<PurchasesCrumb items={[<CrumbLink key="r" to="/b/$businessId/purchases/receipts" businessId={businessId} label={t('nav.purchases.receipts')} />, order ? t('purchases.receipt.fromOrder', { number: order.number }) : t('purchases.receipts.new')]} />}
        actions={
          <>
            <Button variant="ghost" size="sm" label={t('common.cancel')} onClick={() => window.history.back()} />
            <SaveButton size="sm" label={t('purchases.receipt.save')} loading={save.isPending} disabled={!supplier || used.length === 0} onClick={() => save.mutate()} />
          </>
        }
      />
      <PageContent>
        <div className="flex flex-wrap gap-4">
          <SupplierPicker businessId={businessId} className="min-w-[240px] flex-[2]" value={supplier} onChange={setSupplier} error={fe.supplier_id} disabled={Boolean(order)} />
          <DateInput className="w-[160px]" label={t('purchases.f.date')} value={date} onChange={setDate} error={fe.date} />
          <Select className="w-[220px]" label={t('purchases.f.warehouse')} value={warehouse || warehouses.defaultId || ''} onChange={setWarehouse} options={warehouses.options} error={fe.warehouse_id} />
          <TextField fieldClassName="min-w-[160px] flex-1" label={t('purchases.f.deliveryNote')} value={ref} onChange={(e) => setRef(e.target.value)} />
        </div>
        <div onKeyDown={onKeyDown} className="flex flex-col rounded-[10px] border border-border">
          <div className="flex h-[34px] items-center gap-3 rounded-t-[10px] border-b border-border bg-canvas px-4">
            <p className={cx(head, 'w-[260px] shrink-0')}>{t('purchases.line.item')}</p>
            <p className={cx(head, 'min-w-0 flex-1')}>{t('purchases.line.description')}</p>
            {order && <p className={cx(head, 'w-24 shrink-0 text-right')}>{t('purchases.receipt.open')}</p>}
            <p className={cx(head, 'w-32 shrink-0 text-right')}>{t('purchases.receipt.qty')}</p>
            {!order && <p className={cx(head, 'w-36 shrink-0 text-right')}>{t('purchases.receipt.unitCost')}</p>}
            <div className="w-7 shrink-0" />
          </div>
          {lines.map((l, i) => {
            const n = used.indexOf(l)
            const err = n >= 0 ? (fe[`lines.${n}.qty`] ?? fe[`lines.${n}.item_id`] ?? fe[`lines.${n}.order_line_id`] ?? fe[`lines.${n}.unit_cost`]) : undefined
            const unit = l.unit_id ? unitCode.get(l.unit_id) : l.item_id ? unitCode.get(items.byId.get(l.item_id)?.unit_id ?? '') : undefined
            return (
              <div key={l.key} {...LINE} className={cx('flex flex-col border-b border-border px-4 py-1.5 last:border-b-0', err && 'bg-negative-tint/40')}>
                <div className="flex items-center gap-3">
                  <div className="w-[260px] shrink-0">
                    <ItemPicker businessId={businessId} use="purchase" stockedOnly value={l.item_id} onChange={(v, it) => set(i, { item_id: v, description: l.description || (it?.name ?? ''), unit_cost: l.unit_cost || (it?.buy_price ?? '') })} placeholder={t('purchases.line.pickItem')} disabled={Boolean(l.order_line_id)} />
                  </div>
                  <input
                    className="h-8 min-w-0 flex-1 rounded-[8px] border border-transparent bg-transparent px-2 text-[14px] text-ink outline-none hover:border-border focus:border-carbon"
                    value={l.description}
                    aria-label={t('purchases.line.description')}
                    onChange={(e) => set(i, { description: e.target.value })}
                  />
                  {order && <p className="w-24 shrink-0 text-right font-mono text-[13px] text-ink-dim">{l.open}</p>}
                  <QtyInput bare className="w-32 shrink-0" aria-label={t('purchases.receipt.qty')} value={l.qty} onChange={(v) => set(i, { qty: v.replace('-', '') })} suffix={unit} />
                  {!order && <MoneyInput bare className="w-36 shrink-0" aria-label={t('purchases.receipt.unitCost')} value={l.unit_cost} onChange={(v) => set(i, { unit_cost: v })} />}
                  <button
                    type="button"
                    aria-label={t('purchases.line.remove')}
                    disabled={lines.length <= 1}
                    onClick={() => setLines((ls) => ls.filter((_, j) => j !== i))}
                    className="flex size-7 shrink-0 items-center justify-center rounded-[6px] text-ink-faint hover:bg-raised hover:text-ink disabled:opacity-30"
                  >
                    ×
                  </button>
                </div>
                {err && <p className="pt-1 pl-2 text-[12px] text-negative">{err}</p>}
              </div>
            )
          })}
          {!order && (
            <div className="px-4 py-2">
              <button type="button" className="h-8 text-[13px] font-medium text-ink hover:underline" onClick={add}>
                + {t('purchases.line.add')}
              </button>
            </div>
          )}
        </div>
        {fe.lines && <Notice tone="error">{fe.lines}</Notice>}
        <Textarea label={t('purchases.f.memo')} value={memo} onChange={(e) => setMemo(e.target.value)} rows={2} />
        {save.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
      </PageContent>
    </>
  )
}
