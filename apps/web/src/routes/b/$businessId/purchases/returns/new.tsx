import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Card, DateInput, EmptyState, PageContent, PageSpinner, Select, Table, TBody, TD, TH, THead, Textarea, TextField, TopBar, TR } from '@notulen/ui'
import { Notice } from '../../../../../components/AuthLayout'
import { QtyInput } from '../../../../../components/InventoryLines'
import { CrumbLink, PurchasesCrumb, SupplierPicker } from '../../../../../components/purchases/common'
import { api, biz } from '../../../../../lib/api'
import { today } from '../../../../../lib/dates'
import { useWarehouseOptions } from '../../../../../lib/inventory'
import { useSave } from '../../../../../lib/mutation'
import { purKeys, remainingQty, usePurchaseDoc, usePurchaseList, type Bill, type PurchaseReturn } from '../../../../../lib/purchases'
import { formatQty } from '../../../../../lib/qty'
import { errorMessage } from '../../../../../lib/errors'
import { SaveButton } from '../../../../../components/SaveButton'

export const Route = createFileRoute('/b/$businessId/purchases/returns/new')({
  validateSearch: (s: Record<string, unknown>): { bill_id?: string } => ({ bill_id: typeof s.bill_id === 'string' && s.bill_id ? s.bill_id : undefined }),
  component: NewReturn,
})

function NewReturn() {
  const { businessId } = Route.useParams()
  const t = useT()
  const navigate = useNavigate({ from: Route.fullPath })
  const { bill_id } = Route.useSearch()
  const [supplier, setSupplier] = useState<string | null>(null)
  const bills = usePurchaseList(businessId, 'purchase-bills', { supplier_id: supplier ?? undefined }, Boolean(supplier) && !bill_id)
  const bill = usePurchaseDoc<Bill>(businessId, 'purchase-bills', bill_id)
  const crumb = <PurchasesCrumb items={[<CrumbLink key="r" to="/b/$businessId/purchases/returns" businessId={businessId} label={t('nav.purchases.returns')} />, t('purchases.returns.new')]} />
  if (!bill_id) {
    return (
      <>
        <TopBar title={crumb} />
        <PageContent width="form">
          <p className="text-[13px] text-ink-dim">{t('purchases.return.intro')}</p>
          <SupplierPicker canCreate={false} businessId={businessId} value={supplier} onChange={setSupplier} />
          {supplier && (
            <Select
              label={t('purchases.col.bill')}
              value=""
              placeholder={bills.isPending ? t('common.loading') : t('purchases.return.pickBill')}
              onChange={(v) => void navigate({ search: { bill_id: v } })}
              options={(bills.data ?? []).filter((b) => b.status !== 'void').map((b) => ({ value: b.id, label: `${b.number}${b.reference ? ` · ${b.reference}` : ''}` }))}
            />
          )}
        </PageContent>
      </>
    )
  }
  if (!bill.data) {
    return (
      <>
        <TopBar title={crumb} />
        <PageContent>{bill.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  return <ReturnForm key={bill.data.id} businessId={businessId} bill={bill.data} />
}

function ReturnForm({ businessId, bill }: { businessId: string; bill: Bill }) {
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const warehouses = useWarehouseOptions(businessId)
  const [date, setDate] = useState(today())
  const [warehouse, setWarehouse] = useState(bill.warehouse_id ?? '')
  const [note, setNote] = useState('')
  const [memo, setMemo] = useState('')
  const [qty, setQty] = useState<Record<string, string>>({})
  const lines = bill.lines.filter((l) => l.id)
  const chosen = lines.filter((l) => qty[l.id ?? ''] && Number(qty[l.id ?? '']) > 0)
  const hasItems = chosen.some((l) => l.line_type === 'item')
  const save = useSave<void, PurchaseReturn>({
    mutationFn: (_: void, ctx) =>
      api.post<PurchaseReturn>(
        biz(businessId, '/purchase-returns'),
        {
          date,
          bill_id: bill.id,
          warehouse_id: hasItems ? warehouse || bill.warehouse_id || warehouses.defaultId : null,
          return_note_number: note,
          memo,
          lines: chosen.map((l) => ({ bill_line_id: l.id, qty: qty[l.id ?? ''], description: l.description })),
        },
        ctx,
      ),
    invalidate: () => [purKeys.all(businessId), ['biz', businessId, 'ledger'], ['biz', businessId, 'inventory']],
    success: 'purchases.return.created',
    onSuccess: (r) => void navigate({ to: '/b/$businessId/purchases/returns/$returnId', params: { businessId, returnId: r.id } }),
  })
  const fe = save.fieldErrors
  return (
    <>
      <TopBar
        title={<PurchasesCrumb items={[<CrumbLink key="r" to="/b/$businessId/purchases/returns" businessId={businessId} label={t('nav.purchases.returns')} />, t('purchases.return.forBill', { number: bill.number })]} />}
        actions={
          <>
            <Button variant="ghost" size="sm" label={t('common.cancel')} onClick={() => window.history.back()} />
            <SaveButton size="sm" label={t('purchases.return.save')} loading={save.isPending} disabled={chosen.length === 0} onClick={() => save.mutate()} />
          </>
        }
      />
      <PageContent>
        <p className="text-[13px] text-ink-dim">{t('purchases.return.explain', { supplier: bill.supplier_name })}</p>
        <div className="flex flex-wrap gap-4">
          <DateInput className="w-[160px]" label={t('purchases.f.date')} value={date} min={bill.date.slice(0, 10)} onChange={setDate} error={fe.date} />
          <TextField fieldClassName="min-w-[200px] flex-1" label={t('purchases.f.returnNote')} value={note} onChange={(e) => setNote(e.target.value)} error={fe.return_note_number} />
          {hasItems && <Select className="w-[220px]" label={t('purchases.f.warehouse')} value={warehouse || warehouses.defaultId || ''} onChange={setWarehouse} options={warehouses.options} error={fe.warehouse_id} />}
        </div>
        <Card title={t('purchases.lines')}>
          <Table>
            <THead>
              <tr>
                <TH>{t('purchases.line.what')}</TH>
                <TH align="right" className="w-24">
                  {t('purchases.return.billed')}
                </TH>
                <TH align="right" className="w-24">
                  {t('purchases.return.already')}
                </TH>
                <TH align="right" className="w-36">
                  {t('purchases.line.price')}
                </TH>
                <TH align="right" className="w-36">
                  {t('purchases.return.qty')}
                </TH>
              </tr>
            </THead>
            <TBody>
              {lines.map((l) => {
                const id = l.id ?? ''
                const open = remainingQty(l.qty, l.qty_returned)
                const n = chosen.indexOf(l)
                const err = n >= 0 ? (fe[`lines.${n}.qty`] ?? fe[`lines.${n}.bill_line_id`]) : undefined
                const blocked = l.line_type === 'asset' || open === '0'
                return (
                  <TR key={id}>
                    <TD className="text-[13px]">
                      {l.line_type === 'asset' ? l.asset_name || l.description : l.description}
                      {l.line_type === 'asset' && <span className="block text-[12px] text-ink-faint">{t('purchases.return.assetNo')}</span>}
                      {err && <span className="block text-[12px] text-negative">{err}</span>}
                    </TD>
                    <TD align="right" mono muted>
                      {formatQty(l.qty, locale)}
                    </TD>
                    <TD align="right" mono muted>
                      {formatQty(l.qty_returned ?? '0', locale)}
                    </TD>
                    <TD align="right" mono>
                      <Amount value={l.unit_price} symbol={false} />
                    </TD>
                    <TD align="right">
                      <QtyInput bare aria-label={t('purchases.return.qty')} value={qty[id] ?? ''} disabled={blocked} onChange={(v) => setQty((q) => ({ ...q, [id]: v.replace('-', '') }))} />
                    </TD>
                  </TR>
                )
              })}
            </TBody>
          </Table>
        </Card>
        {fe.lines && <Notice tone="error">{fe.lines}</Notice>}
        <Textarea label={t('purchases.f.memo')} value={memo} onChange={(e) => setMemo(e.target.value)} rows={2} />
        <p className="text-[12px] text-ink-faint">{t('purchases.return.credit')}</p>
        {save.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
      </PageContent>
    </>
  )
}
