import { useMemo, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useLocale, useT } from '@notulen/i18n'
import { Breadcrumb, Checkbox, Combobox, DateInput, EmptyState, formatIDR, PageContent, Select, Spinner, Textarea, TopBar } from '@notulen/ui'
import { QtyInput } from '../../../../../components/InventoryLines'
import { useBankOptions } from '../../../../../components/SalesShared'
import { api, biz } from '../../../../../lib/api'
import { today } from '../../../../../lib/dates'
import { useWarehouseOptions } from '../../../../../lib/inventory'
import { useSave } from '../../../../../lib/mutation'
import { formatQty } from '../../../../../lib/qty'
import { salesKeys, useInvoice, useInvoices, type ReturnInput, type SalesReturn } from '../../../../../lib/sales'
import { SaveButton } from '../../../../../components/SaveButton'

export const Route = createFileRoute('/b/$businessId/sales/returns/new')({
  validateSearch: (s: Record<string, unknown>): { invoice_id?: string } => ({ invoice_id: typeof s.invoice_id === 'string' ? s.invoice_id : undefined }),
  component: NewReturn,
})

/**
 * Retur penjualan against one posted invoice. Amounts are prorated by the
 * server from the invoice lines; the credit first reduces the invoice
 * balance, the rest is refunded or kept as customer credit.
 */
function NewReturn() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const banks = useBankOptions(businessId)
  const warehouses = useWarehouseOptions(businessId)
  const [invoiceId, setInvoiceId] = useState<string | null>(search.invoice_id ?? null)
  const invoices = useInvoices(businessId, {}, !search.invoice_id)
  const invoiceOptions = useMemo(
    () => (invoices.data ?? []).filter((i) => i.state === 'posted').map((i) => ({ value: i.id, label: i.number, hint: `${i.contact_name} · ${formatIDR(i.total)}` })),
    [invoices.data],
  )
  const inv = useInvoice(businessId, invoiceId ?? undefined)
  const [date, setDate] = useState(today())
  const [reason, setReason] = useState('')
  const [warehouseId, setWarehouseId] = useState<string | null>(null)
  const [refund, setRefund] = useState<string | null>(null)
  const [qty, setQty] = useState<Record<string, string>>({})
  const [restock, setRestock] = useState<Record<string, boolean>>({})
  const save = useSave({
    mutationFn: (body: ReturnInput, ctx) => api.post<SalesReturn>(biz(businessId, '/sales/returns'), body, ctx),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'ledger'], ['biz', businessId, 'inventory']],
    success: 'sales.return.saved',
    onSuccess: (r) => void navigate({ to: '/b/$businessId/sales/returns/$returnId', params: { businessId, returnId: r.id } }),
  })
  const fe = save.fieldErrors
  const lines = inv.data?.lines ?? []
  const items = lines.filter((l) => qty[l.id] && qty[l.id] !== '0').map((l) => ({ invoice_line_id: l.id, qty: qty[l.id] ?? '0', restock: restock[l.id] ?? true }))

  return (
    <>
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="l" to="/b/$businessId/sales/returns" params={{ businessId }} className="hover:text-ink">
                {t('sales.returns')}
              </Link>,
              t('sales.return.new'),
            ]}
          />
        }
        actions={
          <SaveButton
            size="sm"
            label={t('common.save')}
            disabled={!invoiceId || items.length === 0}
            loading={save.isPending}
            onClick={() => save.mutate({ date, invoice_id: invoiceId ?? '', warehouse_id: warehouseId, reason, refund_account_id: refund, items })}
          />
        }
      />
      <PageContent>
        <div className="grid grid-cols-3 gap-4 max-[900px]:grid-cols-1">
          {search.invoice_id ? (
            <div className="flex flex-col gap-1.5">
              <p className="text-[13px] font-medium text-ink">{t('sales.invoice')}</p>
              <p className="flex h-9 items-center font-mono text-[14px] text-ink">
                {inv.data ? `${inv.data.number} · ${inv.data.contact_name}` : '…'}
              </p>
            </div>
          ) : (
            <Combobox label={t('sales.invoice')} value={invoiceId} options={invoiceOptions} onChange={setInvoiceId} error={fe.invoice_id} />
          )}
          <DateInput label={t('sales.field.date')} value={date} onChange={setDate} error={fe.date} min={inv.data?.date} />
          {warehouses.options.length > 1 && (
            <Select label={t('sales.field.warehouse')} value={warehouseId ?? ''} options={[{ value: '', label: t('sales.field.warehouseDefault') }, ...warehouses.options]} onChange={(v) => setWarehouseId(v || null)} />
          )}
        </div>
        {!invoiceId ? (
          <div className="rounded-[10px] border border-border bg-surface">
            <EmptyState title={t('sales.return.pickInvoice')} />
          </div>
        ) : inv.isPending ? (
          <div className="flex justify-center py-10">
            <Spinner />
          </div>
        ) : (
          <div className="overflow-hidden rounded-[10px] border border-border bg-surface">
            <div className="grid grid-cols-[minmax(0,1fr)_100px_130px_130px_110px] gap-3 border-b border-border bg-canvas px-5 py-2 text-[12px] text-ink-faint">
              <p>{t('sales.line.item')}</p>
              <p className="text-right">{t('sales.return.sold')}</p>
              <p className="text-right">{t('sales.line.price')}</p>
              <p className="text-right">{t('sales.return.qty')}</p>
              <p>{t('sales.return.restock')}</p>
            </div>
            {lines.map((l, i) => (
              <div key={l.id} className="grid grid-cols-[minmax(0,1fr)_100px_130px_130px_110px] items-center gap-3 border-b border-border px-5 py-1.5 text-[13px] last:border-b-0">
                <p className="truncate text-ink">{l.description}</p>
                <p className="text-right font-mono text-ink-dim">{formatQty(l.qty, locale)}</p>
                <p className="text-right font-mono text-ink-dim">{formatIDR(l.unit_price, { symbol: false })}</p>
                <QtyInput bare value={qty[l.id] ?? ''} aria-label={t('sales.return.qty')} error={fe[`items.${i}.qty`]} onChange={(v) => setQty((q) => ({ ...q, [l.id]: v }))} />
                {l.item_id ? <Checkbox checked={restock[l.id] ?? true} onChange={(v) => setRestock((r) => ({ ...r, [l.id]: v }))} /> : <span />}
              </div>
            ))}
          </div>
        )}
        {fe.items && <p className="text-[12px] text-negative">{fe.items}</p>}
        <div className="grid grid-cols-2 gap-4 max-[900px]:grid-cols-1">
          <Textarea label={t('sales.return.reason')} value={reason} rows={2} onChange={(e) => setReason(e.target.value)} />
          <Combobox
            label={t('sales.return.refundAccount')}
            value={refund}
            options={[{ value: '', label: t('sales.return.keepCredit') }, ...banks.options]}
            onChange={(v) => setRefund(v || null)}
            helper={t('sales.return.refundHelp')}
            error={fe.refund_account_id}
          />
        </div>
      </PageContent>
    </>
  )
}
