import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useDeferredValue, useMemo, useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, buttonClasses, Checkbox, EmptyState, PageContent, PageSpinner, SearchField, Table, Tabs, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { InventoryCrumb, InventoryTabs } from '../../../../components/InventoryTabs'
import { can } from '../../../../lib/grants'
import { ITEM_TYPES, qtyByItem, useItemCategories, useItems, useLowStock, useStockOnHand, useUnits, type ItemType } from '../../../../lib/inventory'
import { formatQty } from '../../../../lib/qty'
import { useBusiness } from '../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/inventory/')({ component: Items })

type TypeTab = 'all' | ItemType

function Items() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const [type, setType] = useState<TypeTab>('all')
  const [search, setSearch] = useState('')
  const [archived, setArchived] = useState(false)
  const q = useDeferredValue(search.trim())
  const items = useItems(businessId, { type: type === 'all' ? undefined : type, q: q || undefined, archived })
  const stock = useStockOnHand(businessId)
  const low = useLowStock(businessId)
  const units = useUnits(businessId).data
  const categories = useItemCategories(businessId).data
  const onHand = useMemo(() => qtyByItem(stock.data?.rows ?? []), [stock.data])
  const unitCode = useMemo(() => new Map((units ?? []).map((u) => [u.id, u.code])), [units])
  const catName = useMemo(() => new Map((categories ?? []).map((c) => [c.id, c.name])), [categories])
  const lowIds = useMemo(() => new Set((low.data ?? []).map((r) => r.item_id)), [low.data])
  const rows = items.data ?? []

  return (
    <>
      <TopBar
        title={<InventoryCrumb businessId={businessId} items={[t('inventory.tab.items')]} />}
        actions={
          can(grants, 'inventory', 'create') && (
            <Link to="/b/$businessId/inventory/items/new" params={{ businessId }} className={buttonClasses({ size: 'sm' })}>
              {t('inventory.item.new')}
            </Link>
          )
        }
      />
      <PageContent>
        <InventoryTabs businessId={businessId} />
        {lowIds.size > 0 && (
          <Link to="/b/$businessId/inventory/stock" params={{ businessId }} search={{ low: true }} className="flex items-center justify-between rounded-[10px] border border-warning/40 bg-warning-tint px-4 py-3 text-[13px] text-ink hover:border-warning">
            <span>{t('inventory.lowStock.banner', { count: lowIds.size })}</span>
            <span className="font-medium">{t('common.seeAll')} →</span>
          </Link>
        )}
        <div className="flex flex-wrap items-center gap-4">
          <Tabs<TypeTab>
            value={type}
            onChange={setType}
            options={[{ value: 'all', label: t('inventory.type.all') }, ...ITEM_TYPES.map((ty) => ({ value: ty, label: t(`inventory.type.${ty}`) }))]}
          />
          <div className="ml-auto flex items-center gap-4">
            <Checkbox checked={archived} onChange={setArchived} label={t('inventory.showArchived')} />
            <SearchField className="w-64" shortcut="" value={search} onChange={(e) => setSearch(e.target.value)} placeholder={t('inventory.item.search')} aria-label={t('inventory.item.search')} />
          </div>
        </div>
        <div className="overflow-hidden rounded-[10px] border border-border">
          {items.isPending ? (
            <PageSpinner />
          ) : items.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState
              title={q ? t('inventory.item.noMatch') : t('inventory.item.empty')}
              description={q ? undefined : t('inventory.item.emptyBody')}
              action={
                !q &&
                can(grants, 'inventory', 'create') && (
                  <Link to="/b/$businessId/inventory/items/new" params={{ businessId }} className={buttonClasses({ size: 'sm' })}>
                    {t('inventory.item.new')}
                  </Link>
                )
              }
            />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH className="w-36">{t('inventory.item.code')}</TH>
                  <TH>{t('inventory.item.name')}</TH>
                  <TH className="w-40">{t('inventory.item.category')}</TH>
                  <TH className="w-36">{t('inventory.item.type')}</TH>
                  <TH align="right" className="w-40">
                    {t('inventory.onHand')}
                  </TH>
                  <TH align="right" className="w-40">
                    {t('inventory.item.sellPrice')}
                  </TH>
                </tr>
              </THead>
              <TBody>
                {rows.map((it) => {
                  const qty = onHand.get(it.id)
                  return (
                    <TR key={it.id} onClick={() => void navigate({ to: '/b/$businessId/inventory/items/$itemId', params: { businessId, itemId: it.id } })}>
                      <TD mono className="text-[13px]">
                        {it.code}
                      </TD>
                      <TD>
                        <span className="flex items-center gap-2">
                          <span className="truncate">{it.name}</span>
                          {it.is_archived && <Badge tone="faint">{t('inventory.archived')}</Badge>}
                          {lowIds.has(it.id) && <Badge tone="warning">{t('inventory.lowStock.badge')}</Badge>}
                        </span>
                        {it.units && it.units.length > 0 && (
                          <span className="block truncate text-[12px] text-ink-faint">
                            {it.units.map((u) => `1 ${u.unit_code} = ${formatQty(u.factor, locale)} ${(it.unit_id && unitCode.get(it.unit_id)) || ''}`.trim()).join(' · ')}
                          </span>
                        )}
                      </TD>
                      <TD muted className="text-[13px]">
                        {(it.category_id && catName.get(it.category_id)) || '–'}
                      </TD>
                      <TD muted className="text-[13px]">
                        {t(`inventory.type.${it.type}`)}
                      </TD>
                      <TD align="right" mono>
                        {it.track_stock ? (
                          <>
                            {formatQty(qty ?? '0', locale)} <span className="font-sans text-[12px] text-ink-faint">{(it.unit_id && unitCode.get(it.unit_id)) || ''}</span>
                          </>
                        ) : (
                          <span className="text-ink-faint">–</span>
                        )}
                      </TD>
                      <TD align="right" mono>
                        <Amount value={it.sell_price} symbol={false} />
                      </TD>
                    </TR>
                  )
                })}
              </TBody>
            </Table>
          )}
        </div>
      </PageContent>
    </>
  )
}
