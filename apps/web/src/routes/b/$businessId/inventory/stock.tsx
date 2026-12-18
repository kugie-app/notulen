import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Amount, Card, EmptyState, PageContent, PageSpinner, SegmentedControl, Select, Table, TBody, TD, TH, THead, TopBar, TotalRow, TR } from '@notulen/ui'
import { InventoryCrumb, InventoryTabs } from '../../../../components/InventoryTabs'
import { useLowStock, useStockOnHand, useWarehouseOptions } from '../../../../lib/inventory'
import { formatQty, qtyNumber } from '../../../../lib/qty'

interface StockSearch {
  warehouse?: string
  low?: boolean
}

export const Route = createFileRoute('/b/$businessId/inventory/stock')({
  validateSearch: (s: Record<string, unknown>): StockSearch => ({
    warehouse: typeof s.warehouse === 'string' && s.warehouse ? s.warehouse : undefined,
    low: s.low === true || s.low === 'true' ? true : undefined,
  }),
  component: Stock,
})

const ALL = '__all'

function Stock() {
  const { businessId } = Route.useParams()
  const { warehouse, low } = Route.useSearch()
  const t = useT()
  const navigate = useNavigate({ from: Route.fullPath })
  const wh = useWarehouseOptions(businessId)

  return (
    <>
      <TopBar
        title={<InventoryCrumb businessId={businessId} items={[t('inventory.tab.stock')]} />}
        actions={
          <>
            <SegmentedControl
              size="sm"
              value={low ? 'low' : 'all'}
              onChange={(v) => void navigate({ search: (s) => ({ ...s, low: v === 'low' ? true : undefined }) })}
              options={[
                { value: 'all', label: t('inventory.stock.all') },
                { value: 'low', label: t('inventory.lowStock') },
              ]}
            />
            {!low && (
              <Select
                className="w-56"
                value={warehouse ?? ALL}
                onChange={(v) => void navigate({ search: (s) => ({ ...s, warehouse: v === ALL ? undefined : v }) })}
                options={[{ value: ALL, label: t('inventory.allWarehouses') }, ...wh.options]}
              />
            )}
          </>
        }
      />
      <PageContent>
        <InventoryTabs businessId={businessId} />
        {low ? <LowStock businessId={businessId} /> : <OnHand businessId={businessId} warehouseId={warehouse} />}
      </PageContent>
    </>
  )
}

function OnHand({ businessId, warehouseId }: { businessId: string; warehouseId?: string }) {
  const t = useT()
  const { locale } = useLocale()
  const q = useStockOnHand(businessId, { warehouse_id: warehouseId })
  const rows = q.data?.rows ?? []
  return (
    <Card>
      {q.isPending ? (
        <PageSpinner />
      ) : q.error ? (
        <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
      ) : rows.length === 0 ? (
        <EmptyState title={t('inventory.stock.empty')} description={t('inventory.stock.emptyBody')} />
      ) : (
        <>
          <Table>
            <THead>
              <tr>
                <TH className="w-36">{t('inventory.item.code')}</TH>
                <TH>{t('inventory.item.name')}</TH>
                {!warehouseId && <TH className="w-48">{t('inventory.warehouse')}</TH>}
                <TH align="right" className="w-36">
                  {t('inventory.onHand')}
                </TH>
                <TH align="right" className="w-40">
                  {t('inventory.avgCost')}
                </TH>
                <TH align="right" className="w-44">
                  {t('inventory.value')}
                </TH>
              </tr>
            </THead>
            <TBody>
              {rows.map((r) => {
                const below = qtyNumber(r.min_stock) > 0 && qtyNumber(r.qty) < qtyNumber(r.min_stock)
                return (
                  <TR key={`${r.item_id}:${r.warehouse_id}`}>
                    <TD mono className="text-[13px]">
                      <Link to="/b/$businessId/inventory/stock-card" params={{ businessId }} search={{ item: r.item_id, warehouse: r.warehouse_id }} className="hover:underline">
                        {r.item_code}
                      </Link>
                    </TD>
                    <TD className="text-[13px]">{r.item_name}</TD>
                    {!warehouseId && (
                      <TD muted className="text-[13px]">
                        {r.warehouse_name}
                      </TD>
                    )}
                    <TD align="right" mono className={qtyNumber(r.qty) < 0 ? 'text-negative' : below ? 'text-warning' : undefined}>
                      {formatQty(r.qty, locale)}
                    </TD>
                    <TD align="right" mono>
                      <Amount value={r.avg_cost} symbol={false} />
                    </TD>
                    <TD align="right" mono>
                      <Amount value={r.value} symbol={false} />
                    </TD>
                  </TR>
                )
              })}
            </TBody>
          </Table>
          <div className="flex justify-end border-t border-border px-4 py-3">
            <div className="w-[360px]">
              <TotalRow emphasis label={t('inventory.stock.totalValue')} value={<Amount value={q.data.total_value} />} />
            </div>
          </div>
        </>
      )}
    </Card>
  )
}

function LowStock({ businessId }: { businessId: string }) {
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const [byWarehouse, setByWarehouse] = useState(false)
  const q = useLowStock(businessId, true, byWarehouse)
  const rows = q.data ?? []
  return (
    <Card
      title={t('inventory.lowStock')}
      meta={
        <span className="flex items-center gap-3">
          <span className="hidden lg:inline">{t('inventory.lowStock.meta')}</span>
          <SegmentedControl<'total' | 'warehouse'>
            size="sm"
            aria-label={t('inventory.lowStock')}
            value={byWarehouse ? 'warehouse' : 'total'}
            onChange={(v) => setByWarehouse(v === 'warehouse')}
            options={[
              { value: 'total', label: t('inventory.lowStock.total') },
              { value: 'warehouse', label: t('inventory.lowStock.byWarehouse') },
            ]}
          />
        </span>
      }
    >
      {q.isPending ? (
        <PageSpinner />
      ) : q.error ? (
        <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
      ) : rows.length === 0 ? (
        <EmptyState title={t('inventory.lowStock.empty')} description={t('inventory.lowStock.emptyBody')} />
      ) : (
        <Table>
          <THead>
            <tr>
              <TH className="w-36">{t('inventory.item.code')}</TH>
              <TH>{t('inventory.item.name')}</TH>
              {byWarehouse && <TH className="w-48">{t('inventory.warehouse')}</TH>}
              <TH align="right" className="w-40">
                {t('inventory.onHand')}
              </TH>
              <TH align="right" className="w-40">
                {t('inventory.item.minStock')}
              </TH>
              <TH align="right" className="w-40">
                {t('inventory.lowStock.short')}
              </TH>
            </tr>
          </THead>
          <TBody>
            {rows.map((r) => (
              <TR key={`${r.item_id}:${r.warehouse_id ?? ''}`} onClick={() => void navigate({ to: '/b/$businessId/inventory/items/$itemId', params: { businessId, itemId: r.item_id } })}>
                <TD mono className="text-[13px]">
                  {r.code}
                </TD>
                <TD className="text-[13px]">{r.name}</TD>
                {byWarehouse && (
                  <TD muted className="text-[13px]">
                    {r.warehouse_name || '–'}
                  </TD>
                )}
                <TD align="right" mono className="text-warning">
                  {formatQty(r.qty, locale)}
                </TD>
                <TD align="right" mono>
                  {formatQty(r.min_stock, locale)}
                </TD>
                <TD align="right" mono className="text-negative">
                  {formatQty(String(Math.max(0, qtyNumber(r.min_stock) - qtyNumber(r.qty)).toFixed(4)), locale)}
                </TD>
              </TR>
            ))}
          </TBody>
        </Table>
      )}
    </Card>
  )
}
