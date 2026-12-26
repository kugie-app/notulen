import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Card, EmptyState, formatIDR, PageContent, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TotalRow, TR, toCents } from '@notulen/ui'
import { ConfirmAction, CrumbLink, Facts, PdfButton, PurchasesCrumb, StatusBadge } from '../../../../../components/purchases/common'
import { EmailOrderButton } from '../../../../../components/purchases/EmailDialog'
import { useContactOptions } from '../../../../../lib/contacts'
import { can } from '../../../../../lib/grants'
import { useWarehouseOptions } from '../../../../../lib/inventory'
import { usePurchaseDoc, type Order } from '../../../../../lib/purchases'
import { formatQty } from '../../../../../lib/qty'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/orders/$orderId')({ component: OrderPage })

function OrderPage() {
  const { businessId, orderId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const suppliers = useContactOptions(businessId, 'supplier')
  const warehouses = useWarehouseOptions(businessId)
  const q = usePurchaseDoc<Order>(businessId, 'purchase-orders', orderId)
  const o = q.data
  const crumb = (
    <PurchasesCrumb
      items={[
        <CrumbLink key="o" to="/b/$businessId/purchases/orders" businessId={businessId} label={t('nav.purchases.orders')} />,
        <span key="n" className="flex items-center gap-2">
          {o?.number ?? '…'}
          {o && <StatusBadge status={o.status} />}
        </span>,
      ]}
    />
  )
  if (!o) {
    return (
      <>
        <TopBar title={crumb} />
        <PageContent>{q.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  const openish = o.status === 'open' || o.status === 'partial'
  const canEdit = can(grants, 'purchases', 'edit')
  const canCreate = can(grants, 'purchases', 'create')
  const hasStock = o.lines.some((l) => l.item_id)
  const emails = suppliers.byId.get(o.supplier_id)?.emails ?? []
  return (
    <>
      <TopBar
        title={crumb}
        actions={
          <>
            {o.status !== 'void' && can(grants, 'purchases', 'delete') && (
              <ConfirmAction
                businessId={businessId}
                variant="ghost"
                confirmVariant="danger"
                label={t('purchases.void')}
                title={t('purchases.order.void.title', { number: o.number })}
                body={t('purchases.order.void.body')}
                path={`/purchase-orders/${o.id}/void`}
                success="purchases.voided"
              />
            )}
            {canEdit && openish && (
              <ConfirmAction businessId={businessId} label={t('purchases.order.close')} title={t('purchases.order.close.title')} body={t('purchases.order.close.body')} path={`/purchase-orders/${o.id}/close`} success="purchases.order.closed" />
            )}
            {canEdit && o.status === 'closed' && (
              <ConfirmAction businessId={businessId} label={t('purchases.order.reopen')} title={t('purchases.order.reopen.title')} path={`/purchase-orders/${o.id}/reopen`} success="purchases.order.reopened" />
            )}
            {canCreate && <Button variant="ghost" size="sm" label={t('form.duplicate')} onClick={() => void navigate({ to: '/b/$businessId/purchases/orders/new', params: { businessId }, search: { copy: o.id } })} />}
            <PdfButton businessId={businessId} path={`/purchase-orders/${o.id}/pdf`} fileName={o.number} />
            {canEdit && o.status !== 'void' && <EmailOrderButton businessId={businessId} orderId={o.id} defaultTo={emails} />}
            {canEdit && openish && <Button variant="secondary" size="sm" label={t('common.edit')} onClick={() => void navigate({ to: '/b/$businessId/purchases/orders/$orderId/edit', params: { businessId, orderId: o.id } })} />}
            {canCreate && openish && hasStock && (
              <Button variant="secondary" size="sm" label={t('purchases.order.receive')} onClick={() => void navigate({ to: '/b/$businessId/purchases/receipts/new', params: { businessId }, search: { order_id: o.id } })} />
            )}
            {canCreate && openish && <Button size="sm" label={t('purchases.order.bill')} onClick={() => void navigate({ to: '/b/$businessId/purchases/bills/new', params: { businessId }, search: { order_id: o.id } })} />}
          </>
        }
      />
      <PageContent>
        {o.request_id && o.approved_total && (
          <p className="rounded-[10px] bg-canvas px-4 py-3 text-[13px] leading-5 text-ink-dim">
            {t('prq.order.banner', { amount: formatIDR(o.approved_total) })}{' '}
            <Link to="/b/$businessId/purchase-requests/$requestId" params={{ businessId, requestId: o.request_id }} className="font-medium text-ink underline underline-offset-2">
              {t('prq.order.see')}
            </Link>
          </p>
        )}
        <Facts
          items={[
            [t('purchases.f.supplier'), o.supplier_name],
            [t('purchases.f.date'), formatDate(o.date, locale)],
            [t('purchases.f.expected'), o.expected_date ? formatDate(o.expected_date, locale) : '–'],
            [t('purchases.f.supplierRef'), o.supplier_ref || '–'],
            [t('purchases.f.warehouse'), (o.warehouse_id && warehouses.byId.get(o.warehouse_id)?.name) || '–'],
          ]}
        />
        <Card title={t('purchases.lines')}>
          <Table>
            <THead>
              <tr>
                <TH>{t('purchases.line.what')}</TH>
                <TH align="right" className="w-24">
                  {t('purchases.line.qty')}
                </TH>
                <TH align="right" className="w-24">
                  {t('purchases.order.received')}
                </TH>
                <TH align="right" className="w-24">
                  {t('purchases.order.billed')}
                </TH>
                <TH align="right" className="w-36">
                  {t('purchases.line.price')}
                </TH>
                <TH align="right" className="w-36">
                  {t('purchases.line.total')}
                </TH>
              </tr>
            </THead>
            <TBody>
              {o.lines.map((l, i) => (
                <TR key={l.id ?? i}>
                  <TD className="text-[13px]">{l.description}</TD>
                  <TD align="right" mono>
                    {formatQty(l.qty, locale)}
                  </TD>
                  <TD align="right" mono muted>
                    {l.item_id ? formatQty(l.qty_received ?? '0', locale) : '–'}
                  </TD>
                  <TD align="right" mono muted>
                    {formatQty(l.qty_billed ?? '0', locale)}
                  </TD>
                  <TD align="right" mono>
                    <Amount value={l.unit_price} symbol={false} />
                  </TD>
                  <TD align="right" mono>
                    <Amount value={l.total ?? '0'} symbol={false} />
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </Card>
        <div className="flex gap-6 max-[1180px]:flex-col">
          <p className="min-w-0 flex-1 text-[13px] whitespace-pre-wrap text-ink-dim">{o.memo}</p>
          <div className="flex w-[340px] shrink-0 flex-col gap-[10px] max-[1180px]:w-full">
            <TotalRow label={t('purchases.tot.subtotal')} value={<Amount value={o.subtotal} symbol={false} />} />
            {toCents(o.discount_total) ? <TotalRow label={t('purchases.tot.discount')} value={<Amount value={`-${o.discount_total}`} symbol={false} />} /> : null}
            <TotalRow label={t('purchases.tot.ppn')} value={<Amount value={o.ppn} symbol={false} />} />
            <TotalRow emphasis label={t('purchases.tot.orderTotal')} value={<Amount value={o.total} />} />
          </div>
        </div>
      </PageContent>
    </>
  )
}
