import { useMemo, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Breadcrumb, Button, buttonClasses, Card, EmptyState, PageContent, PageSpinner, Table, TBody, TD, TH, THead, toCents, TopBar, TR } from '@notulen/ui'
import { ConvertDialog } from '../../../../../components/SalesDialogs'
import { SalesDocView, useDocDates } from '../../../../../components/SalesDocView'
import { ConfirmDialog, DocStatusBadge, InfoRow, PdfButton } from '../../../../../components/SalesShared'
import { figuresFromDoc, TotalsBlock } from '../../../../../components/SalesTotals'
import { api, biz } from '../../../../../lib/api'
import { errorMessage } from '../../../../../lib/errors'
import { can } from '../../../../../lib/grants'
import { useSave } from '../../../../../lib/mutation'
import { formatQty } from '../../../../../lib/qty'
import { useBusiness } from '../../../../../lib/queries'
import { salesKeys, useOrder, type ConvertRequest, type Delivery, type Invoice, type Order } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/orders/$orderId')({ component: OrderPage })

type Open = null | 'delivery' | 'invoice' | 'void' | 'close'

const pos = (v: string | undefined) => (toCents(v ?? '0') ?? 0n) > 0n

function OrderPage() {
  const { businessId, orderId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const q = useOrder(businessId, orderId)
  const grants = useBusiness(businessId).data?.grants
  const [open, setOpen] = useState<Open>(null)
  const dates = useDocDates()
  const canEdit = can(grants, 'sales', 'edit')
  const canCreate = can(grants, 'sales', 'create')
  const inv = [salesKeys.all(businessId), ['biz', businessId, 'ledger'], ['biz', businessId, 'inventory']]

  const act = useSave({
    mutationFn: (what: 'close' | 'void', ctx) => api.post<Order>(biz(businessId, `/sales/orders/${orderId}/${what}`), {}, ctx),
    invalidate: () => inv,
    success: 'sales.order.updated',
    onSuccess: () => setOpen(null),
  })
  const toDelivery = useSave({
    mutationFn: (req: ConvertRequest, ctx) => api.post<Delivery>(biz(businessId, `/sales/orders/${orderId}/delivery`), req, ctx),
    invalidate: () => inv,
    success: 'sales.delivery.created',
    quietCodes: ['exceeds_remaining', 'nothing_remaining'],
    onSuccess: (d) => void navigate({ to: '/b/$businessId/sales/deliveries/$deliveryId', params: { businessId, deliveryId: d.id } }),
  })
  const toInvoice = useSave({
    mutationFn: (req: ConvertRequest, ctx) => api.post<Invoice>(biz(businessId, `/sales/orders/${orderId}/invoice`), req, ctx),
    invalidate: () => inv,
    success: 'sales.invoice.created',
    quietCodes: ['exceeds_remaining', 'nothing_remaining'],
    onSuccess: (i) => void navigate({ to: '/b/$businessId/sales/invoices/$invoiceId', params: { businessId, invoiceId: i.id } }),
  })

  const order = q.data
  const progress = useMemo(() => new Map((order?.progress ?? []).map((p) => [p.line_id, p])), [order])
  if (q.isPending) return <PageSpinner />
  if (q.error || !order) return <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
  const isOpen = order.state === 'open'
  const toShip = (order.lines ?? []).filter((l) => pos(progress.get(l.id)?.remaining_to_ship))
  const sources = toShip.map((line) => ({ line, remaining: progress.get(line.id)?.remaining_to_ship ?? null }))

  return (
    <>
      <TopBar
        title={
          <div className="flex items-center gap-3">
            <Breadcrumb
              items={[
                <Link key="l" to="/b/$businessId/sales/orders" params={{ businessId }} className="hover:text-ink">
                  {t('sales.orders')}
                </Link>,
                <span key="n" className="font-mono">
                  {order.number}
                </span>,
              ]}
            />
            <DocStatusBadge status={order.status} />
          </div>
        }
        actions={
          <>
            {canCreate && (
              <Link to="/b/$businessId/sales/orders/new" params={{ businessId }} search={{ copy: orderId }} className={buttonClasses({ variant: 'ghost', size: 'sm' })}>
                {t('form.duplicate')}
              </Link>
            )}
            <PdfButton businessId={businessId} path={`/sales/orders/${order.id}/pdf`} name={order.number} />
            {canEdit && isOpen && (
              <Link to="/b/$businessId/sales/orders/$orderId/edit" params={{ businessId, orderId }} className={buttonClasses({ variant: 'secondary', size: 'sm' })}>
                {t('common.edit')}
              </Link>
            )}
            {canCreate && isOpen && toShip.length > 0 && (
              <>
                <Button size="sm" variant="secondary" label={t('sales.order.toDelivery')} onClick={() => setOpen('delivery')} />
                <Button size="sm" label={t('sales.order.toInvoice')} onClick={() => setOpen('invoice')} />
              </>
            )}
          </>
        }
      />
      <PageContent>
        <div className="grid grid-cols-[minmax(0,1fr)_360px] gap-8 max-[1180px]:grid-cols-1">
          <div className="flex min-w-0 flex-col gap-6">
            <Card title={t('sales.order.progress')}>
              <Table>
                <THead>
                  <TR>
                    <TH>{t('sales.line.item')}</TH>
                    <TH align="right">{t('sales.line.qty')}</TH>
                    <TH align="right">{t('sales.order.delivered')}</TH>
                    <TH align="right">{t('sales.order.invoiced')}</TH>
                    <TH align="right">{t('sales.order.toShip')}</TH>
                  </TR>
                </THead>
                <TBody>
                  {(order.lines ?? []).map((l) => {
                    const p = progress.get(l.id)
                    return (
                      <TR key={l.id}>
                        <TD>{l.description}</TD>
                        <TD align="right" mono>
                          {formatQty(l.qty, locale)}
                        </TD>
                        <TD align="right" mono muted>
                          {formatQty(p?.delivered ?? '0', locale)}
                        </TD>
                        <TD align="right" mono muted>
                          {formatQty(p?.invoiced ?? '0', locale)}
                        </TD>
                        <TD align="right" mono className={pos(p?.remaining_to_ship) ? 'font-medium' : 'text-ink-faint'}>
                          {formatQty(p?.remaining_to_ship ?? '0', locale)}
                        </TD>
                      </TR>
                    )
                  })}
                </TBody>
              </Table>
            </Card>
            <SalesDocView businessId={businessId} doc={order} kind="order" dates={dates(order.date, 'expected', order.expected_date)} />
          </div>
          <div className="flex flex-col gap-4">
            <section className="flex flex-col gap-1 rounded-[12px] border border-border bg-surface p-5">
              <InfoRow label={t('sales.field.customer')}>{order.contact_name}</InfoRow>
              <InfoRow label={t('sales.field.orderDate')}>{formatDate(order.date, locale)}</InfoRow>
              <InfoRow label={t('sales.field.expectedDate')}>{order.expected_date ? formatDate(order.expected_date, locale) : ''}</InfoRow>
              {order.quote_id && (
                <InfoRow label={t('sales.quote')}>
                  <Link to="/b/$businessId/sales/quotes/$quoteId" params={{ businessId, quoteId: order.quote_id }} className="hover:underline">
                    {t('sales.open')} →
                  </Link>
                </InfoRow>
              )}
              {order.reference && <InfoRow label={t('sales.field.reference')}>{order.reference}</InfoRow>}
              {canEdit && isOpen && (
                <div className="flex gap-2 pt-2">
                  <Button size="sm" variant="secondary" label={t('sales.order.close')} onClick={() => setOpen('close')} />
                  <Button size="sm" variant="ghost" label={t('sales.void')} onClick={() => setOpen('void')} />
                </div>
              )}
            </section>
            <section className="flex flex-col gap-3 rounded-[12px] bg-canvas p-5">
              <TotalsBlock totals={figuresFromDoc(order)} code={order.transaction_code} />
            </section>
          </div>
        </div>
      </PageContent>

      {open === 'delivery' && (
        <ConvertDialog
          open
          onClose={() => setOpen(null)}
          title={t('sales.order.toDelivery')}
          description={t('sales.convert.partialHint')}
          sources={sources}
          confirm={t('sales.order.toDelivery')}
          pending={toDelivery.isPending}
          error={toDelivery.error}
          onConfirm={(req) => toDelivery.mutate(req)}
        />
      )}
      {open === 'invoice' && (
        <ConvertDialog
          open
          onClose={() => setOpen(null)}
          title={t('sales.order.toInvoice')}
          description={t('sales.order.toInvoiceHint')}
          sources={sources}
          confirm={t('sales.order.toInvoice')}
          allowDraft
          pending={toInvoice.isPending}
          error={toInvoice.error}
          onConfirm={(req) => toInvoice.mutate(req)}
        />
      )}
      <ConfirmDialog
        open={open === 'void' || open === 'close'}
        onClose={() => setOpen(null)}
        danger={open === 'void'}
        title={t(open === 'close' ? 'sales.order.closeTitle' : 'sales.order.voidTitle', { number: order.number })}
        body={act.error ? errorMessage(act.error, t) : open === 'close' ? t('sales.order.closeBody') : undefined}
        confirm={open === 'close' ? t('sales.order.close') : t('sales.void')}
        pending={act.isPending}
        onConfirm={() => act.mutate(open === 'close' ? 'close' : 'void')}
      />
    </>
  )
}
