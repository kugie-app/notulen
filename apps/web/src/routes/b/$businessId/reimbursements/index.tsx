import { useEffect, useMemo, useRef, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT, type MessageKey } from '@notulen/i18n'
import { Amount, Breadcrumb, buttonClasses, cx, EmptyState, formatIDR, PageContent, PageHeading, PageSpinner, SearchField, Table, Tabs, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { PayList } from '../../../../components/reimbursements/PayPanel'
import { KeyBar, StatusBadge } from '../../../../components/reimbursements/Shared'
import { dateOnly, monthRange } from '../../../../lib/dates'
import { can } from '../../../../lib/grants'
import { useKeys } from '../../../../lib/keys'
import { useBusiness } from '../../../../lib/queries'
import { totalOf, useReimbursements, type ReimbursementRow } from '../../../../lib/reimbursements'

const TABS = ['all', 'draft', 'waiting', 'returned', 'approved', 'paid', 'mine'] as const
type Tab = (typeof TABS)[number]
const OWN: Tab[] = ['all', 'draft', 'waiting', 'returned', 'approved', 'paid']
const TEAM: Tab[] = ['approved', 'waiting', 'paid', 'all', 'mine']

interface Search {
  tab?: Tab
  q?: string
  /** A request to pay, chosen beforehand. */
  pay?: string
}

export const Route = createFileRoute('/b/$businessId/reimbursements/')({
  validateSearch: (s: Record<string, unknown>): Search => ({
    tab: TABS.includes(s.tab as Tab) ? (s.tab as Tab) : undefined,
    q: typeof s.q === 'string' && s.q ? s.q : undefined,
    pay: typeof s.pay === 'string' ? s.pay : undefined,
  }),
  component: ReimbursementsPage,
})

function ReimbursementsPage() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const team = can(grants, 'expenses')
  const tabs = team ? TEAM : OWN
  const tab = search.tab && tabs.includes(search.tab) ? search.tab : tabs[0]!
  const list = useReimbursements(businessId, team && tab !== 'mine' ? 'all' : 'mine')
  const rows = useMemo(() => list.data ?? [], [list.data])
  const inTab = (r: ReimbursementRow, x: Tab) => x === 'all' || x === 'mine' || r.status === x
  const q = (search.q ?? '').toLowerCase()
  const shown = rows.filter((r) => inTab(r, tab) && (!q || [r.title, r.number, team ? r.user_name : ''].some((s) => s.toLowerCase().includes(q))))
  const paying = team && tab === 'approved'
  const people = team && tab !== 'mine'
  const canCreate = can(grants, 'reimbursements', 'create')

  const [cursor, setCursor] = useState(-1)
  useEffect(() => setCursor(-1), [tab, search.q])
  const at = Math.min(cursor, shown.length - 1)
  const body = useRef<HTMLDivElement>(null)
  useEffect(() => {
    body.current?.querySelector('[data-cursor]')?.scrollIntoView({ block: 'nearest' })
  }, [at])
  const open = (r: ReimbursementRow) =>
    r.status === 'draft'
      ? void navigate({ to: '/b/$businessId/reimbursements/edit', params: { businessId }, search: { id: r.id } })
      : void navigate({ to: '/b/$businessId/reimbursements/$reimbursementId', params: { businessId, reimbursementId: r.id } })
  const create = () => void navigate({ to: '/b/$businessId/reimbursements/edit', params: { businessId }, search: {} })
  const move = (d: number) => setCursor(Math.max(0, Math.min(shown.length - 1, at + d)))
  useKeys({
    ...(paying ? {} : { j: () => move(1), k: () => move(-1), arrowdown: () => move(1), arrowup: () => move(-1), enter: shown[at] ? () => open(shown[at]!) : undefined }),
    n: canCreate ? create : undefined,
  })

  const newLink = canCreate ? (
    <Link to="/b/$businessId/reimbursements/edit" params={{ businessId }} search={{}} className={buttonClasses({ size: 'sm' })}>
      {t('rmb.new')}
      <span aria-hidden className="font-mono text-[11px] opacity-60 max-md:hidden">
        N
      </span>
    </Link>
  ) : undefined
  const count = (x: Tab) => rows.filter((r) => r.status === x).length
  // Counts belong to the loaded list; "mine" and "all" load different ones.
  const tabLabel = (x: Tab): MessageKey => (x === 'approved' && team ? 'rmb.tab.payable' : `rmb.tab.${x}`)
  const month = monthRange()
  const paidNow = rows.filter((r) => r.status === 'paid' && dateOnly(r.paid_on) >= month.from && dateOnly(r.paid_on) <= month.to)
  const filtered = Boolean(q) || tab !== tabs[0]
  const title = t(team ? 'nav.reimbursements' : 'nav.myReimbursements')

  return (
    <div className="flex min-h-full flex-1 flex-col">
      <TopBar className="max-md:px-5" title={<Breadcrumb items={[title]} />} actions={newLink} />
      <PageContent className="max-md:px-5 max-md:py-5">
        <PageHeading title={title} />
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3 md:gap-4">
          {(
            [
              ['waiting', rows.filter((r) => r.status === 'waiting')],
              ['approved', rows.filter((r) => r.status === 'approved')],
              ['paid', paidNow],
            ] as const
          ).map(([k, rs]) => (
            <div key={k} className="flex flex-col gap-1 rounded-[10px] border border-border px-5 py-4 max-sm:flex-row max-sm:items-center max-sm:justify-between max-sm:py-3">
              <p className="text-[12px] text-ink-dim">{t(`rmb.stat.${k}`)}</p>
              <p className="font-mono text-[20px] leading-7 font-semibold text-ink max-sm:text-[15px]">{list.isPending ? '…' : formatIDR(totalOf(rs))}</p>
            </div>
          ))}
        </div>
        <div className="flex flex-wrap items-end justify-between gap-3">
          <Tabs
            className="max-w-full overflow-x-auto overflow-y-hidden border-b-0"
            value={tab}
            onChange={(v) => void navigate({ search: (s) => ({ q: s.q, tab: v === tabs[0] ? undefined : v }), replace: true })}
            options={tabs.map((x) => ({ value: x, label: <span className="whitespace-nowrap">{t(tabLabel(x))}</span>, count: !team && !['all', 'paid', 'mine'].includes(x) ? count(x) || undefined : team && tab !== 'mine' && (x === 'approved' || x === 'waiting') ? count(x) || undefined : undefined }))}
          />
          <SearchField className="w-full sm:w-64" shortcut="" aria-label={t('rmb.search')} placeholder={t('rmb.search')} value={search.q ?? ''} onChange={(e) => void navigate({ search: (s) => ({ ...s, q: e.target.value || undefined }), replace: true })} />
        </div>
        {list.isPending ? (
          <PageSpinner />
        ) : list.error ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : paying ? (
          <PayList key={search.pay ?? ''} businessId={businessId} rows={shown} canPay={can(grants, 'expenses', 'create')} first={search.pay} />
        ) : shown.length === 0 ? (
          <div className="rounded-[10px] border border-border">
            {filtered && rows.length > 0 ? <EmptyState title={t('rmb.emptyFiltered')} /> : <EmptyState title={t('rmb.empty.title')} description={t('rmb.empty.body')} action={newLink} />}
          </div>
        ) : (
          <div ref={body}>
            <div className="hidden overflow-hidden rounded-[10px] border border-border md:block [&_th]:border-t-0">
              <Table className="min-w-[640px]">
                <THead>
                  <tr>
                    <TH className="w-32">{t('rmb.col.number')}</TH>
                    <TH>{t('rmb.col.title')}</TH>
                    {people && <TH className="w-44">{t('rmb.col.person')}</TH>}
                    <TH className="w-28">{t('rmb.col.date')}</TH>
                    <TH className="w-44">{t('rmb.col.status')}</TH>
                    <TH align="right" className="w-36">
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
                        <span className={cx('block max-w-[360px] truncate', !r.title && 'text-ink-dim')}>{r.title || t('rmb.noTitle')}</span>
                        {r.status === 'returned' && r.note && <span className="block max-w-[360px] truncate text-[12px] text-warning">{r.note}</span>}
                      </TD>
                      {people && (
                        <TD muted className="text-[13px]">
                          <span className="block max-w-[170px] truncate">{r.user_name}</span>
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
                      <span className="truncate text-[15px] font-medium text-ink">{r.title || t('rmb.noTitle')}</span>
                      <Amount value={r.total} className="text-[14px]" />
                    </span>
                    <span className="flex w-full items-center justify-between gap-3">
                      <span className="truncate text-[13px] text-ink-dim">{[people && r.user_name, formatDate(r.submitted_at ?? r.created_at, locale, 'short'), t('rmb.receipts', { n: r.receipts })].filter(Boolean).join(' · ')}</span>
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
          ...(paying
            ? []
            : ([
                ['J K', t('rmb.key.move')],
                ['↵', t('rmb.key.open')],
              ] as Array<[string, string]>)),
          ...(canCreate ? ([['N', t('rmb.key.new')]] as Array<[string, string]>) : []),
        ]}
      />
    </div>
  )
}
