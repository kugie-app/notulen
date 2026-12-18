import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, Card, EmptyState, PageContent, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { ConfirmAction, CrumbLink, Facts, PurchasesCrumb, StatusBadge } from '../../../../../components/purchases/common'
import { can } from '../../../../../lib/grants'
import { useWarehouseOptions } from '../../../../../lib/inventory'
import { differentUnit, usePurchaseDoc, type Receipt } from '../../../../../lib/purchases'
import { formatQty } from '../../../../../lib/qty'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/receipts/$receiptId')({ component: ReceiptPage })

function ReceiptPage() {
  const { businessId, receiptId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const warehouses = useWarehouseOptions(businessId)
  const q = usePurchaseDoc<Receipt>(businessId, 'goods-receipts', receiptId)
  const r = q.data
  const crumb = (
    <PurchasesCrumb
      items={[
        <CrumbLink key="r" to="/b/$businessId/purchases/receipts" businessId={businessId} label={t('nav.purchases.receipts')} />,
        <span key="n" className="flex items-center gap-2">
          {r?.number ?? '…'}
          {r && <StatusBadge status={r.status} />}
        </span>,
      ]}
    />
  )
  if (!r) {
    return (
      <>
        <TopBar title={crumb} />
        <PageContent>{q.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  return (
    <>
      <TopBar
        title={crumb}
        actions={
          <>
            {r.status === 'posted' && can(grants, 'purchases', 'delete') && (
              <ConfirmAction
                businessId={businessId}
                variant="ghost"
                confirmVariant="danger"
                label={t('purchases.void')}
                title={t('purchases.receipt.void.title', { number: r.number })}
                body={t('purchases.receipt.void.body')}
                path={`/goods-receipts/${r.id}/void`}
                success="purchases.voided"
              />
            )}
            {r.status === 'posted' && can(grants, 'purchases', 'create') && (
              <Button size="sm" label={t('purchases.receipt.bill')} onClick={() => void navigate({ to: '/b/$businessId/purchases/bills/new', params: { businessId }, search: { receipt_id: r.id } })} />
            )}
          </>
        }
      />
      <PageContent>
        <Facts
          items={[
            [t('purchases.f.supplier'), r.supplier_name],
            [t('purchases.f.date'), formatDate(r.date, locale)],
            [t('purchases.f.warehouse'), warehouses.byId.get(r.warehouse_id)?.name ?? '–'],
            [t('purchases.f.deliveryNote'), r.supplier_ref || '–'],
            [
              t('purchases.receipt.order'),
              r.order_id ? (
                <Link key="o" to="/b/$businessId/purchases/orders/$orderId" params={{ businessId, orderId: r.order_id }} className="underline">
                  {t('purchases.receipt.seeOrder')}
                </Link>
              ) : (
                '–'
              ),
            ],
          ]}
        />
        <Card title={t('purchases.lines')}>
          <Table>
            <THead>
              <tr>
                <TH>{t('purchases.line.item')}</TH>
                <TH align="right" className="w-28">
                  {t('purchases.receipt.qty')}
                </TH>
                <TH align="right" className="w-28">
                  {t('purchases.order.billed')}
                </TH>
                <TH align="right" className="w-36">
                  {t('purchases.receipt.unitCost')}
                </TH>
                <TH align="right" className="w-36">
                  {t('purchases.line.total')}
                </TH>
              </tr>
            </THead>
            <TBody>
              {r.lines.map((l, i) => (
                <TR key={l.id ?? i}>
                  <TD className="text-[13px]">{l.description}</TD>
                  <TD align="right" mono>
                    {formatQty(l.qty, locale)}
                  </TD>
                  <TD align="right" mono muted>
                    {formatQty(l.qty_billed ?? '0', locale)}
                    {differentUnit(l) && l.base_qty_billed != null && (
                      <span className="block text-[11px] text-ink-faint">{t('purchases.receipt.baseQty', { n: formatQty(l.base_qty_billed, locale) })}</span>
                    )}
                  </TD>
                  <TD align="right" mono>
                    <Amount value={l.unit_cost} symbol={false} />
                  </TD>
                  <TD align="right" mono>
                    <Amount value={l.total ?? '0'} symbol={false} />
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </Card>
        <p className="text-[12px] text-ink-faint">{t('purchases.receipt.grniNote')}</p>
        {r.memo && <p className="text-[13px] whitespace-pre-wrap text-ink-dim">{r.memo}</p>}
      </PageContent>
    </>
  )
}
