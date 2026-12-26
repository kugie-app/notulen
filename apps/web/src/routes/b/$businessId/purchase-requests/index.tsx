import { useEffect, useMemo, useRef, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Breadcrumb, buttonClasses, cx, EmptyState, PageContent, PageHeading, PageSpinner, SearchField, Table, Tabs, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { KeyBar, StatusBadge } from '../../../../components/reimbursements/Shared'
import { purchaseTitle } from '../../../../lib/approvals'
import { can } from '../../../../lib/grants'
import { useKeys } from '../../../../lib/keys'
import { usePurchaseRequests, type PurchaseRequestRow } from '../../../../lib/purchaseRequests'
import { useBusiness } from '../../../../lib/queries'

const TABS = ['all', 'draft', 'waiting', 'returned', 'approved', 'mine'] as const
type Tab = (typeof TABS)[number]
const OWN: Tab[] = ['all', 'draft', 'waiting', 'returned', 'approved']
const TEAM: Tab[] = ['waiting', 'approved', 'all', 'mine']

interface Search {
  tab?: Tab
  q?: string
}

export const Route = createFileRoute('/b/$businessId/purchase-requests/')({
  validateSearch: (s: Record<string, unknown>): Search => ({
    tab: TABS.includes(s.tab as Tab) ? (s.tab as Tab) : undefined,
    q: typeof s.q === 'string' && s.q ? s.q : undefined,
  }),
  component: PurchaseRequestsPage,
})

/** The member's own requests, and everyone's for people who see purchases. */
function PurchaseRequestsPage() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const team = can(grants, 'purchases')
  const tabs = team ? TEAM : OWN
  const list = usePurchaseRequests(businessId, team && search.tab !== 'mine' ? 'all' : 'mine')
  const rows = useMemo(() => list.data ?? [], [list.data])
  const count = (x: Tab) => rows.filter((r) => r.status === x).length
  // Without anything waiting, everyone's list starts at all of them.
  const first: Tab = team && list.data && count('waiting') === 0 ? 'all' : tabs[0]!
  const tab = search.tab && tabs.includes(search.tab) ? search.tab : first
  const q = (search.q ?? '').toLowerCase()
  const shown = rows.filter((r) => (tab === 'all' || tab === 'mine' || r.status === tab) && (!q || [r.title, r.number, r.supplier_name, team ? r.user_name : ''].some((s) => s.toLowerCase().includes(q))))
  const people = team && tab !== 'mine'
  const canCreate = can(grants, 'reimbursements', 'create')

  const [cursor, setCursor] = useState(-1)
  useEffect(() => setCursor(-1), [tab, search.q])
  const at = Math.min(cursor, shown.length - 1)
  const body = useRef<HTMLDivElement>(null)
  useEffect(() => {
    body.current?.querySelector('[data-cursor]')?.scrollIntoView({ block: 'nearest' })
  }, [at])
  const open = (r: PurchaseRequestRow) =>
    r.status === 'draft'
      ? void navigate({ to: '/b/$businessId/purchase-requests/edit', params: { businessId }, search: { id: r.id } })
      : void navigate({ to: '/b/$businessId/purchase-requests/$requestId', params: { businessId, requestId: r.id } })
  const move = (d: number) => setCursor(Math.max(0, Math.min(shown.length - 1, at + d)))
  useKeys({
    j: () => move(1),
    k: () => move(-1),
    arrowdown: () => move(1),
    arrowup: () => move(-1),
    enter: shown[at] ? () => open(shown[at]!) : undefined,
    n: canCreate ? () => void navigate({ to: '/b/$businessId/purchase-requests/edit', params: { businessId }, search: {} }) : undefined,
  })
  const newLink = canCreate ? (
    <Link to="/b/$businessId/purchase-requests/edit" params={{ businessId }} search={{}} className={buttonClasses({ size: 'sm' })}>
      {t('prq.new')}
      <span aria-hidden className="font-mono text-[11px] opacity-60 max-md:hidden">
        N
      </span>
    </Link>
  ) : undefined

  return (
    <div className="flex min-h-full flex-1 flex-col">
      <TopBar className="max-md:px-5" title={<Breadcrumb items={[t('nav.purchaseRequests')]} />} actions={newLink} />
      <PageContent className="max-md:px-5 max-md:py-5">
        <PageHeading title={t('nav.purchaseRequests')} />
        <div className="flex flex-wrap items-end justify-between gap-3">
          <Tabs
            className="max-w-full overflow-x-auto overflow-y-hidden border-b-0"
            value={tab}
            onChange={(v) => void navigate({ search: (s) => ({ q: s.q, tab: v }), replace: true })}
            options={tabs.map((x) => ({ value: x, label: <span className="whitespace-nowrap">{t(`rmb.tab.${x}`)}</span>, count: x === 'waiting' || (!team && (x === 'draft' || x === 'returned')) ? count(x) || undefined : undefined }))}
          />
          <SearchField className="w-full sm:w-64" shortcut="" aria-label={t('prq.search')} placeholder={t('prq.search')} value={search.q ?? ''} onChange={(e) => void navigate({ search: (s) => ({ ...s, q: e.target.value || undefined }), replace: true })} />
        </div>
        {list.isPending ? (
          <PageSpinner />
        ) : list.error ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : shown.length === 0 ? (
          <div className="rounded-[10px] border border-border">{rows.length > 0 ? <EmptyState title={t('rmb.emptyFiltered')} /> : <EmptyState title={t('prq.empty.title')} description={t('prq.empty.body')} action={newLink} />}</div>
        ) : (
          <div ref={body}>
            <div className="hidden overflow-x-auto rounded-[10px] border border-border md:block [&_th]:border-t-0">
              <Table className="min-w-[720px]">
                <THead>
                  <tr>
                    <TH className="w-32">{t('rmb.col.number')}</TH>
                    <TH>{t('prq.col.title')}</TH>
                    <TH className="w-44">{t('prq.col.supplier')}</TH>
                    {people && <TH className="w-36">{t('rmb.col.person')}</TH>}
                    <TH className="w-24">{t('rmb.col.date')}</TH>
                    <TH className="w-40">{t('rmb.col.status')}</TH>
                    <TH align="right" className="w-32">
                      {t('rmb.col.amount')}
                    </TH>
                  </tr>
                </THead>
                <TBody>
                  {shown.map((r, i) => (
                    <TR key={r.id} selected={i === at} data-cursor={i === at || undefined} onClick={() => open(r)}>
                      <TD mono muted>
                        {r.number || <span className="font-sans">{t('rmb.noNumber')}</span>}
                      </TD>
                      <TD>
                        <span className={cx('block max-w-[320px] truncate', !r.title && 'text-ink-dim')}>{purchaseTitle(r, t)}</span>
                        {r.status === 'returned' && r.note && <span className="block max-w-[320px] truncate text-[12px] text-warning">{r.note}</span>}
                      </TD>
                      <TD muted className="text-[13px]">
                        <span className="block max-w-[170px] truncate">{r.supplier_name || '–'}</span>
                      </TD>
                      {people && (
                        <TD muted className="text-[13px]">
                          <span className="block max-w-[140px] truncate">{r.user_name}</span>
                        </TD>
                      )}
                      <TD muted className="text-[13px]">
                        {formatDate(r.submitted_at ?? r.created_at, locale, 'short')}
                      </TD>
                      <TD>
                        <StatusBadge row={r} />
                      </TD>
                      <TD align="right" mono>
                        <Amount value={r.total} symbol={false} />
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </div>
            <ul className="flex flex-col md:hidden">
              {shown.map((r) => (
                <li key={r.id}>
                  <button type="button" onClick={() => open(r)} className="flex w-full flex-col gap-1.5 border-b border-border py-3.5 text-left">
                    <span className="flex w-full items-baseline justify-between gap-3">
                      <span className="truncate text-[15px] font-medium text-ink">{purchaseTitle(r, t)}</span>
                      <Amount value={r.total} className="text-[14px]" />
                    </span>
                    <span className="flex w-full items-center justify-between gap-3">
                      <span className="truncate text-[13px] text-ink-dim">{[people && r.user_name, r.supplier_name, formatDate(r.submitted_at ?? r.created_at, locale, 'short')].filter(Boolean).join(' · ')}</span>
                      <StatusBadge row={r} />
                    </span>
                    {r.status === 'returned' && r.note && <span className="line-clamp-2 text-[13px] text-warning">{r.note}</span>}
                  </button>
                </li>
              ))}
            </ul>
          </div>
        )}
      </PageContent>
      <KeyBar
        keys={[
          ['J K', t('rmb.key.move')],
          ['↵', t('rmb.key.open')],
          ...(canCreate ? ([['N', t('prq.key.new')]] as Array<[string, string]>) : []),
        ]}
      />
    </div>
  )
}
