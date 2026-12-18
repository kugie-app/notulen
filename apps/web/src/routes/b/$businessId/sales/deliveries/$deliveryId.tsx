import { useMemo, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Breadcrumb, Button, Card, EmptyState, PageContent, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { ConvertDialog } from '../../../../../components/SalesDialogs'
import { ConfirmDialog, DocStatusBadge, InfoRow, PdfButton } from '../../../../../components/SalesShared'
import { api, biz } from '../../../../../lib/api'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useUnits, useWarehouseOptions } from '../../../../../lib/inventory'
import { useSave } from '../../../../../lib/mutation'
import { formatQty } from '../../../../../lib/qty'
import { useBusiness } from '../../../../../lib/queries'
import { salesKeys, useDelivery, useOrder, type ConvertRequest, type Delivery, type Invoice } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/deliveries/$deliveryId')({ component: DeliveryPage })

function DeliveryPage() {
  const { businessId, deliveryId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const q = useDelivery(businessId, deliveryId)
  const d = q.data
  const order = useOrder(businessId, d?.order_id ?? undefined)
  const grants = useBusiness(businessId).data?.grants
  const units = useUnits(businessId)
  const warehouses = useWarehouseOptions(businessId)
  const unitName = useMemo(() => new Map((units.data ?? []).map((u) => [u.id, u.code || u.name])), [units.data])
  const [open, setOpen] = useState<null | 'invoice' | 'void'>(null)
  const inv = [salesKeys.all(businessId), ['biz', businessId, 'ledger'], ['biz', businessId, 'inventory']]
  const voidD = useSave({
    mutationFn: (_: void, ctx) => api.post<Delivery>(biz(businessId, `/sales/deliveries/${deliveryId}/void`), {}, ctx),
    invalidate: () => inv,
    success: 'sales.delivery.voided',
    onSuccess: () => setOpen(null),
  })
  const toInvoice = useSave({
    mutationFn: (req: ConvertRequest, ctx) => api.post<Invoice>(biz(businessId, `/sales/deliveries/${deliveryId}/invoice`), req, ctx),
    invalidate: () => inv,
    success: 'sales.invoice.created',
    quietCodes: ['exceeds_remaining', 'nothing_remaining'],
    onSuccess: (i) => void navigate({ to: '/b/$businessId/sales/invoices/$invoiceId', params: { businessId, invoiceId: i.id } }),
  })
  if (q.isPending) return <PageSpinner />
  if (q.error || !d) return <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
  const posted = d.state === 'posted'
  // The order's progress tells what of each delivered line is not invoiced yet.
  const progress = new Map((order.data?.progress ?? []).map((p) => [p.line_id, p]))
  const sources = (d.lines ?? []).map((line) => ({ line, remaining: line.order_line_id ? (progress.get(line.order_line_id)?.delivered_not_invoiced ?? null) : null }))
  const canInvoice = posted && d.status !== 'invoiced' && can(grants, 'sales', 'create')

  return (
    <>
      <TopBar
        title={
          <div className="flex items-center gap-3">
            <Breadcrumb
              items={[
                <Link key="l" to="/b/$businessId/sales/deliveries" params={{ businessId }} className="hover:text-ink">
                  {t('sales.deliveries')}
                </Link>,
                <span key="n" className="font-mono">
                  {d.number}
                </span>,
              ]}
            />
            <DocStatusBadge status={d.status} />
          </div>
        }
        actions={
          <>
            <PdfButton businessId={businessId} path={`/sales/deliveries/${d.id}/pdf`} name={d.number} />
            {canInvoice && <Button size="sm" label={t('sales.delivery.toInvoice')} onClick={() => setOpen('invoice')} />}
          </>
        }
      />
      <PageContent>
        <div className="grid grid-cols-[minmax(0,1fr)_340px] gap-8 max-[1180px]:grid-cols-1">
          <Card title={t('sales.delivery.items')}>
            <Table>
              <THead>
                <TR>
                  <TH>{t('sales.line.item')}</TH>
                  <TH align="right">{t('sales.line.qty')}</TH>
                  <TH>{t('sales.line.unit')}</TH>
                </TR>
              </THead>
              <TBody>
                {(d.lines ?? []).map((l) => (
                  <TR key={l.id}>
                    <TD>{l.description}</TD>
                    <TD align="right" mono>
                      {formatQty(l.qty, locale)}
                    </TD>
                    <TD muted>{l.unit_id ? unitName.get(l.unit_id) : ''}</TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          </Card>
          <section className="flex flex-col gap-1 self-start rounded-[12px] border border-border bg-surface p-5">
            <InfoRow label={t('sales.field.customer')}>{d.contact_name}</InfoRow>
            <InfoRow label={t('sales.field.date')}>{formatDate(d.date, locale)}</InfoRow>
            <InfoRow label={t('sales.field.warehouse')}>{d.warehouse_id ? warehouses.byId.get(d.warehouse_id)?.name : ''}</InfoRow>
            {d.order_id && (
              <InfoRow label={t('sales.order')}>
                <Link to="/b/$businessId/sales/orders/$orderId" params={{ businessId, orderId: d.order_id }} className="font-mono hover:underline">
                  {order.data?.number ?? '…'}
                </Link>
              </InfoRow>
            )}
            <InfoRow label={t('sales.field.shippingAddress')}>{d.shipping_address}</InfoRow>
            <InfoRow label={t('sales.field.carrier')}>{d.carrier}</InfoRow>
            <InfoRow label={t('sales.field.tracking')} mono>
              {d.tracking_number}
            </InfoRow>
            {d.reference && <InfoRow label={t('sales.field.reference')}>{d.reference}</InfoRow>}
            {d.notes && <InfoRow label={t('sales.field.notes')}>{d.notes}</InfoRow>}
            {posted && can(grants, 'sales', 'edit') && (
              <div className="pt-2">
                <Button size="sm" variant="ghost" label={t('sales.void')} onClick={() => setOpen('void')} />
              </div>
            )}
          </section>
        </div>
      </PageContent>
      {open === 'invoice' && (
        <ConvertDialog
          open
          onClose={() => setOpen(null)}
          title={t('sales.delivery.toInvoice')}
          description={t('sales.convert.partialHint')}
          sources={sources}
          confirm={t('sales.delivery.toInvoice')}
          allowDraft
          pending={toInvoice.isPending}
          error={toInvoice.error}
          onConfirm={(req) => toInvoice.mutate(req)}
        />
      )}
      <ConfirmDialog
        open={open === 'void'}
        onClose={() => setOpen(null)}
        title={t('sales.delivery.voidTitle', { number: d.number })}
        body={voidD.error ? errorMessage(voidD.error, t) : t('sales.delivery.voidBody')}
        confirm={t('sales.void')}
        pending={voidD.isPending}
        onConfirm={() => voidD.mutate()}
      />
    </>
  )
}
