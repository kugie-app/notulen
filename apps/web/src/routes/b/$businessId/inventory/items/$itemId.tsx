import { createFileRoute, Link } from '@tanstack/react-router'
import { useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, buttonClasses, Card, EmptyState, PageContent, PageHeading, PageSpinner, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { InventoryItemForm } from '../../../../../components/InventoryItemForm'
import { InventoryCrumb } from '../../../../../components/InventoryTabs'
import { useItem, useStockOnHand } from '../../../../../lib/inventory'
import { can } from '../../../../../lib/grants'
import { formatQty } from '../../../../../lib/qty'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/inventory/items/$itemId')({ component: ItemPage })

function ItemPage() {
  const { businessId, itemId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const item = useItem(businessId, itemId)
  const stock = useStockOnHand(businessId, { item_id: itemId })
  const rows = stock.data?.rows ?? []

  return (
    <>
      <TopBar
        title={<InventoryCrumb businessId={businessId} items={[item.data?.code ?? '…']} />}
        actions={
          <>
            {item.data && can(grants, 'inventory', 'create') && (
              <Link to="/b/$businessId/inventory/items/new" params={{ businessId }} search={{ copy: itemId }} className={buttonClasses({ variant: 'ghost', size: 'sm' })}>
                {t('form.duplicate')}
              </Link>
            )}
            {item.data?.track_stock && (
              <Link to="/b/$businessId/inventory/stock-card" params={{ businessId }} search={{ item: itemId }} className={buttonClasses({ variant: 'secondary', size: 'sm' })}>
                {t('inventory.card.open')}
              </Link>
            )}
          </>
        }
      />
      <PageContent width="form">
        {item.isPending ? (
          <PageSpinner />
        ) : item.error ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : (
          <>
            <PageHeading
              title={
                <span className="flex items-center gap-3">
                  {item.data.name}
                  {item.data.is_archived && <Badge tone="faint">{t('inventory.archived')}</Badge>}
                </span>
              }
              subtitle={<span className="font-mono">{item.data.code}</span>}
            />
            {item.data.track_stock && (
              <Card title={t('inventory.item.stockByWarehouse')} meta={stock.data && <Amount value={stock.data.total_value} />}>
                {stock.isPending ? (
                  <PageSpinner />
                ) : stock.error ? (
                  <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
                ) : rows.length === 0 ? (
                  <EmptyState title={t('inventory.item.noStock')} />
                ) : (
                  <Table>
                    <THead>
                      <tr>
                        <TH>{t('inventory.warehouse')}</TH>
                        <TH align="right">{t('inventory.onHand')}</TH>
                        <TH align="right">{t('inventory.avgCost')}</TH>
                        <TH align="right">{t('inventory.value')}</TH>
                      </tr>
                    </THead>
                    <TBody>
                      {rows.map((r) => (
                        <TR key={r.warehouse_id}>
                          <TD className="text-[13px]">{r.warehouse_name}</TD>
                          <TD align="right" mono>
                            {formatQty(r.qty, locale)}
                          </TD>
                          <TD align="right" mono>
                            <Amount value={r.avg_cost} symbol={false} />
                          </TD>
                          <TD align="right" mono>
                            <Amount value={r.value} symbol={false} />
                          </TD>
                        </TR>
                      ))}
                    </TBody>
                  </Table>
                )}
              </Card>
            )}
            <InventoryItemForm key={item.data.id} businessId={businessId} item={item.data} />
          </>
        )}
      </PageContent>
    </>
  )
}
