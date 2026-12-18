import { useEffect, useMemo, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Breadcrumb, Button, buttonClasses, EmptyState, PageContent, PageHeading, PageSpinner, SearchField, sumAmounts, Table, Tabs, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { AssetRunDialog } from '../../../../components/AssetRunDialog'
import { AssetStatusBadge, AssetTabs } from '../../../../components/AssetTabs'
import { ASSET_PAGE, useAssetCategories, useAssetPage, type AssetCounts, type AssetStatus } from '../../../../lib/assets'
import { pageRange } from '../../../../lib/inventory'
import { can } from '../../../../lib/grants'
import { useBusiness } from '../../../../lib/queries'

type Filter = '' | AssetStatus

export const Route = createFileRoute('/b/$businessId/assets/')({
  validateSearch: (s: Record<string, unknown>): { status?: AssetStatus; run?: '1' } => {
    const v = s.status
    // ?run=1 opens the depreciation run dialog (the dashboard's "depreciation due" action links here).
    const run = s.run === '1' || s.run === 1 ? ('1' as const) : undefined
    return { ...(v === 'active' || v === 'fully_depreciated' || v === 'disposed' ? { status: v } : {}), ...(run ? { run } : {}) }
  },
  component: AssetsPage,
})

function AssetsPage() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const status: Filter = search.status ?? ''
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(0)
  useEffect(() => setPage(0), [query, status])
  const assets = useAssetPage(businessId, { q: query, status, page })
  const categories = useAssetCategories(businessId)
  const [running, setRunning] = useState(search.run === '1')

  const rows = useMemo(() => assets.data?.rows ?? [], [assets.data])
  const total = assets.data?.total ?? 0
  const counts = assets.data?.counts
  const range = pageRange(page, ASSET_PAGE, total)
  const catName = useMemo(() => new Map((categories.data ?? []).map((c) => [c.id, c.name])), [categories.data])
  const count = (c: AssetCounts, s: Filter) => (s ? c[s] : c.all)
  const totals = {
    cost: sumAmounts(rows.map((a) => a.cost)),
    accumulated: sumAmounts(rows.map((a) => a.accumulated_depreciation)),
    book: sumAmounts(rows.map((a) => a.book_value)),
  }
  const filters: Filter[] = ['', 'active', 'fully_depreciated', 'disposed']

  return (
    <>
      <TopBar
        title={<Breadcrumb items={[t('nav.assets')]} />}
        actions={
          <div className="flex gap-2">
            {can(grants, 'assets', 'create') && <Button variant="secondary" size="sm" label={t('assets.run')} onClick={() => setRunning(true)} />}
            {can(grants, 'assets', 'create') && (
              <Link to="/b/$businessId/assets/new" params={{ businessId }} className={buttonClasses({ size: 'sm' })}>
                {t('assets.new')}
              </Link>
            )}
          </div>
        }
      />
      <PageContent>
        <PageHeading title={t('nav.assets')} subtitle={t('assets.subtitle')} />
        <AssetTabs businessId={businessId} />
        <div className="flex flex-wrap items-end justify-between gap-3">
          <Tabs
            className="border-b-0"
            value={status}
            onChange={(v) => void navigate({ search: v ? { status: v } : {}, replace: true })}
            options={filters.map((s) => ({ value: s, label: t(`assets.status.${s || 'all'}`), count: counts ? count(counts, s) : undefined }))}
          />
          <SearchField className="mb-2 w-72 max-w-full" size="sm" shortcut="" placeholder={t('assets.search')} aria-label={t('assets.search')} value={query} onChange={(e) => setQuery(e.target.value)} />
        </div>
        <div className="overflow-x-auto rounded-[10px] border border-border">
          {assets.isPending ? (
            <PageSpinner />
          ) : assets.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : counts?.all === 0 && !query ? (
            <EmptyState
              title={t('assets.empty')}
              description={t('assets.emptyBody')}
              action={
                can(grants, 'assets', 'create') ? (
                  <Link to="/b/$businessId/assets/new" params={{ businessId }} className={buttonClasses({ size: 'sm' })}>
                    {t('assets.new')}
                  </Link>
                ) : undefined
              }
            />
          ) : rows.length === 0 ? (
            <EmptyState title={t('assets.emptyFiltered')} />
          ) : (
            <Table className="min-w-[960px]">
              <THead>
                <tr>
                  <TH className="w-28">{t('assets.col.number')}</TH>
                  <TH>{t('assets.col.name')}</TH>
                  <TH className="w-28">{t('assets.col.acquired')}</TH>
                  <TH align="right" className="w-36">
                    {t('assets.col.cost')}
                  </TH>
                  <TH align="right" className="w-36">
                    {t('assets.col.accumulated')}
                  </TH>
                  <TH align="right" className="w-36">
                    {t('assets.col.bookValue')}
                  </TH>
                  <TH className="w-36">{t('assets.col.status')}</TH>
                </tr>
              </THead>
              <TBody>
                {rows.map((a) => (
                  <TR key={a.id} onClick={() => void navigate({ to: '/b/$businessId/assets/$assetId', params: { businessId, assetId: a.id } })}>
                    <TD mono muted>
                      {a.number}
                    </TD>
                    <TD className="text-[13px]">
                      <span className="block max-w-[320px] truncate text-ink">{a.name}</span>
                      <span className="block text-[12px] text-ink-faint">{(a.category_id && catName.get(a.category_id)) || t('assets.noCategory')}</span>
                    </TD>
                    <TD muted className="text-[13px]">
                      {formatDate(a.acquisition_date, locale, 'short')}
                    </TD>
                    <TD align="right" mono>
                      <Amount value={a.cost} symbol={false} />
                    </TD>
                    <TD align="right" mono>
                      <Amount value={a.accumulated_depreciation} symbol={false} />
                    </TD>
                    <TD align="right" mono>
                      <Amount value={a.book_value} symbol={false} />
                    </TD>
                    <TD>
                      <AssetStatusBadge status={a.status} />
                    </TD>
                  </TR>
                ))}
                {total <= ASSET_PAGE && (
                <TR className="bg-canvas/50">
                  <TD colSpan={3} className="text-[13px] font-medium">
                    {t('assets.total')}
                  </TD>
                  <TD align="right" mono className="font-medium">
                    <Amount value={totals.cost} symbol={false} />
                  </TD>
                  <TD align="right" mono className="font-medium">
                    <Amount value={totals.accumulated} symbol={false} />
                  </TD>
                  <TD align="right" mono className="font-medium">
                    <Amount value={totals.book} symbol={false} />
                  </TD>
                  <TD />
                </TR>
                )}
              </TBody>
            </Table>
          )}
        </div>
        {total > ASSET_PAGE && (
          <div className="flex items-center justify-end gap-3 text-[13px] text-ink-dim">
            <span>{t('assets.pageRange', { first: range.first, last: range.last, total })}</span>
            <Button size="sm" variant="secondary" label={t('assets.prev')} disabled={page === 0 || assets.isFetching} onClick={() => setPage((p) => Math.max(0, p - 1))} />
            <Button size="sm" variant="secondary" label={t('assets.next')} disabled={page + 1 >= range.pages || assets.isFetching} onClick={() => setPage((p) => p + 1)} />
          </div>
        )}
      </PageContent>
      <AssetRunDialog businessId={businessId} open={running} onClose={() => setRunning(false)} />
    </>
  )
}
