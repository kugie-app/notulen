import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Card, Combobox, DateRangePicker, EmptyState, PageContent, PageSpinner, Select, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import type { ReactNode } from 'react'
import { InventoryCrumb, InventoryTabs } from '../../../../components/InventoryTabs'
import { withMonthDefault } from '../../../../lib/dates'
import { stockSourceKey, useItemOptions, useStockCard, useWarehouseOptions, type StockCardLine } from '../../../../lib/inventory'
import { formatQty, qtyNumber } from '../../../../lib/qty'

interface CardSearch {
  item?: string
  warehouse?: string
  from?: string
  to?: string
}

const str = (v: unknown) => (typeof v === 'string' && v ? v : undefined)
const day = (v: unknown) => (typeof v === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(v) ? v : undefined)

export const Route = createFileRoute('/b/$businessId/inventory/stock-card')({
  validateSearch: (s: Record<string, unknown>): CardSearch => ({ item: str(s.item), warehouse: str(s.warehouse), from: day(s.from), to: day(s.to) }),
  component: StockCardPage,
})

const ALL = '__all'

function StockCardPage() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const { from, to } = withMonthDefault(search)
  const t = useT()
  const navigate = useNavigate({ from: Route.fullPath })
  const items = useItemOptions(businessId, true)
  const wh = useWarehouseOptions(businessId)

  return (
    <>
      <TopBar title={<InventoryCrumb businessId={businessId} items={[t('inventory.tab.card')]} />} actions={<DateRangePicker value={{ from, to }} onChange={(r) => void navigate({ search: (s) => ({ ...s, ...r }) })} />} />
      <PageContent>
        <InventoryTabs businessId={businessId} />
        <div className="flex flex-wrap items-end gap-3">
          <Combobox
            className="w-[360px]"
            label={t('inventory.line.item')}
            value={search.item}
            onChange={(v) => void navigate({ search: (s) => ({ ...s, item: v ?? undefined }) })}
            options={items.options}
            placeholder={t('inventory.line.pickItem')}
          />
          <Select
            className="w-56"
            label={t('inventory.warehouse')}
            value={search.warehouse ?? ALL}
            onChange={(v) => void navigate({ search: (s) => ({ ...s, warehouse: v === ALL ? undefined : v }) })}
            options={[{ value: ALL, label: t('inventory.allWarehouses') }, ...wh.options]}
          />
        </div>
        {search.item ? (
          <CardTable businessId={businessId} itemId={search.item} warehouseId={search.warehouse ?? ''} from={from} to={to} showWarehouse={!search.warehouse} />
        ) : (
          <Card>
            <EmptyState title={t('inventory.card.pick')} description={t('inventory.card.pickBody')} />
          </Card>
        )}
      </PageContent>
    </>
  )
}

function CardTable({ businessId, itemId, warehouseId, from, to, showWarehouse }: { businessId: string; itemId: string; warehouseId: string; from: string; to: string; showWarehouse: boolean }) {
  const t = useT()
  const { locale } = useLocale()
  const q = useStockCard(businessId, itemId, warehouseId, from, to)
  const wh = useWarehouseOptions(businessId)
  const cols = showWarehouse ? 9 : 8
  const summary = (label: string, qty: string, value: string): ReactNode => (
    <TR className="bg-canvas">
      <TD colSpan={cols - 2} className="text-[13px] font-medium">
        {label}
      </TD>
      <TD align="right" mono className="font-medium">
        {formatQty(qty, locale)}
      </TD>
      <TD align="right" mono className="font-medium">
        <Amount value={value} symbol={false} />
      </TD>
    </TR>
  )
  return (
    <Card>
      {q.isPending ? (
        <PageSpinner />
      ) : q.error ? (
        <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
      ) : (
        <div className="overflow-x-auto">
          <Table className="min-w-[960px]">
            <THead>
              <tr>
                <TH className="w-28">{t('ledger.date')}</TH>
                <TH>{t('inventory.card.source')}</TH>
                {showWarehouse && <TH>{t('inventory.warehouse')}</TH>}
                <TH align="right">{t('inventory.card.in')}</TH>
                <TH align="right">{t('inventory.card.out')}</TH>
                <TH align="right">{t('inventory.avgCost')}</TH>
                <TH align="right">{t('inventory.value')}</TH>
                <TH align="right">{t('inventory.card.balanceQty')}</TH>
                <TH align="right">{t('inventory.card.balanceValue')}</TH>
              </tr>
            </THead>
            <TBody>
              {summary(t('ledger.opening'), q.data.opening_qty, q.data.opening_value)}
              {q.data.lines.length === 0 ? (
                <TR>
                  <TD colSpan={cols} muted className="py-6 text-center text-[13px]">
                    {t('inventory.card.empty')}
                  </TD>
                </TR>
              ) : (
                q.data.lines.map((l) => (
                  <TR key={l.move_id}>
                    <TD muted className="text-[13px]">
                      {formatDate(l.date, locale)}
                    </TD>
                    <TD className="text-[13px]">
                      <SourceLink businessId={businessId} line={l} />
                    </TD>
                    {showWarehouse && (
                      <TD muted className="text-[13px]">
                        {wh.byId.get(l.warehouse_id)?.name ?? '…'}
                      </TD>
                    )}
                    <TD align="right" mono>
                      {qtyNumber(l.qty_in) ? formatQty(l.qty_in, locale) : ''}
                    </TD>
                    <TD align="right" mono>
                      {qtyNumber(l.qty_out) ? formatQty(l.qty_out, locale) : ''}
                    </TD>
                    <TD align="right" mono>
                      <Amount value={l.unit_cost} symbol={false} />
                    </TD>
                    <TD align="right" mono>
                      <Amount value={l.value} symbol={false} colorNegative />
                    </TD>
                    <TD align="right" mono className={qtyNumber(l.balance_qty) < 0 ? 'text-negative' : undefined}>
                      {formatQty(l.balance_qty, locale)}
                    </TD>
                    <TD align="right" mono>
                      <Amount value={l.balance_value} symbol={false} />
                    </TD>
                  </TR>
                ))
              )}
              {summary(t('ledger.closing', { date: formatDate(to, locale) }), q.data.closing_qty, q.data.closing_value)}
            </TBody>
          </Table>
        </div>
      )}
    </Card>
  )
}

/** Source label; stock documents link to their own page. */
function SourceLink({ businessId, line }: { businessId: string; line: StockCardLine }) {
  const t = useT()
  const key = stockSourceKey(line.source_type)
  const label = (
    <>
      <span className="text-ink-dim">{t(`inventory.source.${key}`)}</span> <span className="font-mono">{line.source_number}</span>
    </>
  )
  const params = { businessId, docId: line.source_id }
  if (key === 'stock_adjustment')
    return (
      <Link to="/b/$businessId/inventory/adjustments/$docId" params={params} className="hover:underline">
        {label}
      </Link>
    )
  if (key === 'stock_transfer')
    return (
      <Link to="/b/$businessId/inventory/transfers/$docId" params={params} className="hover:underline">
        {label}
      </Link>
    )
  if (key === 'stock_count')
    return (
      <Link to="/b/$businessId/inventory/counts/$docId" params={params} className="hover:underline">
        {label}
      </Link>
    )
  return label
}
