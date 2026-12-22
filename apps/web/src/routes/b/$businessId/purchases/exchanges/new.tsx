import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Card, Checkbox, DateInput, EmptyState, PageContent, PageSpinner, Table, TBody, TD, TH, THead, Textarea, TopBar, TotalRow, TR } from '@notulen/ui'
import { Notice } from '../../../../../components/AuthLayout'
import { CrumbLink, PurchasesCrumb, SupplierPicker } from '../../../../../components/purchases/common'
import { api, biz } from '../../../../../lib/api'
import { today } from '../../../../../lib/dates'
import { useSave } from '../../../../../lib/mutation'
import { purKeys, sumMoney, usePurchaseList, type Exchange } from '../../../../../lib/purchases'
import { errorMessage } from '../../../../../lib/errors'
import { SaveButton } from '../../../../../components/SaveButton'

export const Route = createFileRoute('/b/$businessId/purchases/exchanges/new')({
  validateSearch: (s: Record<string, unknown>): { supplier_id?: string } => ({ supplier_id: typeof s.supplier_id === 'string' && s.supplier_id ? s.supplier_id : undefined }),
  component: NewExchange,
})

function NewExchange() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const [supplier, setSupplier] = useState<string | null>(Route.useSearch().supplier_id ?? null)
  const [date, setDate] = useState(today())
  const [planned, setPlanned] = useState('')
  const [memo, setMemo] = useState('')
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const bills = usePurchaseList(businessId, 'purchase-bills', { supplier_id: supplier ?? undefined, unpaid: true }, Boolean(supplier))
  const rows = bills.data ?? []
  const total = sumMoney(rows.filter((r) => picked.has(r.id)).map((r) => r.balance ?? r.total))
  const save = useSave<void, Exchange>({
    mutationFn: (_: void, ctx) => api.post<Exchange>(biz(businessId, '/invoice-exchanges'), { date, supplier_id: supplier, planned_payment_date: planned || null, memo, bill_ids: [...picked] }, ctx),
    invalidate: () => [purKeys.all(businessId)],
    success: 'purchases.exchange.created',
    onSuccess: (x) => void navigate({ to: '/b/$businessId/purchases/exchanges/$exchangeId', params: { businessId, exchangeId: x.id } }),
  })
  const fe = save.fieldErrors
  const toggle = (id: string, on: boolean) =>
    setPicked((s) => {
      const n = new Set(s)
      if (on) n.add(id)
      else n.delete(id)
      return n
    })
  return (
    <>
      <TopBar
        title={<PurchasesCrumb items={[<CrumbLink key="x" to="/b/$businessId/purchases/exchanges" businessId={businessId} label={t('nav.purchases.exchanges')} />, t('purchases.exchanges.new')]} />}
        actions={
          <>
            <Button variant="ghost" size="sm" label={t('common.cancel')} onClick={() => window.history.back()} />
            <SaveButton size="sm" label={t('purchases.exchange.save')} loading={save.isPending} disabled={!supplier || picked.size === 0} onClick={() => save.mutate()} />
          </>
        }
      />
      <PageContent>
        <p className="text-[13px] text-ink-dim">{t('purchases.exchange.intro')}</p>
        <div className="flex flex-wrap gap-4">
          <SupplierPicker canCreate={false} businessId={businessId} className="min-w-[240px] flex-[2]" value={supplier} onChange={(v) => (setSupplier(v), setPicked(new Set()))} error={fe.supplier_id} />
          <DateInput className="w-[160px]" label={t('purchases.f.date')} value={date} onChange={setDate} error={fe.date} />
          <DateInput className="w-[180px]" label={t('purchases.exchange.planned')} value={planned} min={date} onChange={setPlanned} error={fe.planned_payment_date} />
        </div>
        <Card title={t('purchases.exchange.bills')}>
          {!supplier ? (
            <EmptyState title={t('purchases.alloc.pickSupplier')} />
          ) : bills.isPending ? (
            <PageSpinner />
          ) : rows.length === 0 ? (
            <EmptyState title={t('purchases.alloc.none')} description={t('purchases.alloc.noneBody')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH className="w-10" />
                  <TH>{t('purchases.col.number')}</TH>
                  <TH>{t('purchases.f.supplierInvoice')}</TH>
                  <TH className="w-28">{t('purchases.col.due')}</TH>
                  <TH align="right" className="w-36">
                    {t('purchases.col.balance')}
                  </TH>
                </tr>
              </THead>
              <TBody>
                {rows.map((r) => (
                  <TR key={r.id} onClick={() => toggle(r.id, !picked.has(r.id))}>
                    <TD>
                      <Checkbox checked={picked.has(r.id)} onChange={(v) => toggle(r.id, v)} />
                    </TD>
                    <TD mono>{r.number}</TD>
                    <TD muted className="text-[13px]">
                      {r.reference || '–'}
                    </TD>
                    <TD muted className="text-[13px]">
                      {r.due_date ? formatDate(r.due_date, locale) : '–'}
                    </TD>
                    <TD align="right" mono>
                      <Amount value={r.balance ?? r.total} symbol={false} />
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </Card>
        {fe.bill_ids && <Notice tone="error">{fe.bill_ids}</Notice>}
        <div className="flex gap-6 max-[1180px]:flex-col">
          <Textarea fieldClassName="min-w-0 flex-1" label={t('purchases.f.memo')} value={memo} onChange={(e) => setMemo(e.target.value)} rows={2} />
          <div className="w-[340px] shrink-0 max-[1180px]:w-full">
            <TotalRow emphasis label={t('purchases.exchange.total')} value={<Amount value={total} />} />
          </div>
        </div>
        {save.error && !Object.keys(fe).length ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
      </PageContent>
    </>
  )
}
