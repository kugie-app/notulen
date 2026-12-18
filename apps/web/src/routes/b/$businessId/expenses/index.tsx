import { useMemo, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT, type MessageKey } from '@notulen/i18n'
import { Amount, Breadcrumb, Button, buttonClasses, DateRangePicker, EmptyState, PageContent, PageHeading, PageSpinner, SearchField, sumAmounts, toCents, Table, Tabs, TBody, TD, TH, THead, TopBar, TR, formatIDR, cx } from '@notulen/ui'
import { ExpenseStatusBadge, ExpenseTabs } from '../../../../components/expenses/ExpenseTabs'
import { today, withMonthDefault } from '../../../../lib/dates'
import { isOverdue, useExpenses } from '../../../../lib/expenses'
import { can } from '../../../../lib/grants'
import { useBusiness } from '../../../../lib/queries'

type StatusFilter = '' | 'open' | 'paid' | 'void'
const FILTERS: StatusFilter[] = ['', 'open', 'paid', 'void']
const filterLabel: Record<StatusFilter, MessageKey> = { '': 'expenses.status.all', open: 'expenses.status.open', paid: 'expenses.status.paid', void: 'expenses.status.void' }

interface Search {
  from?: string
  to?: string
  status?: StatusFilter
  q?: string
}

export const Route = createFileRoute('/b/$businessId/expenses/')({
  validateSearch: (s: Record<string, unknown>): Search => {
    const date = (v: unknown) => (typeof v === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(v) ? v : undefined)
    const status = s.status === 'open' || s.status === 'paid' || s.status === 'void' ? s.status : undefined
    // The action center links to ?status=open without a range: show every open expense then.
    return { from: date(s.from), to: date(s.to), status, q: typeof s.q === 'string' && s.q ? s.q : undefined }
  },
  component: ExpensesPage,
})

function ExpensesPage() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const status = search.status ?? ''
  // Open items are listed whatever their date; other tabs default to this month.
  const range = status === 'open' && !search.from && !search.to ? { from: '', to: '' } : withMonthDefault(search)
  const [q, setQ] = useState(search.q ?? '')
  const list = useExpenses(businessId, { from: range.from || undefined, to: range.to || undefined, status: status || undefined, q: search.q })
  const rows = useMemo(() => list.data ?? [], [list.data])
  const now = today()
  const live = rows.filter((r) => r.status !== 'void')
  const stats = {
    spent: sumAmounts(live.map((r) => r.total)),
    unpaid: sumAmounts(live.map((r) => r.balance_due)),
    overdue: sumAmounts(live.filter((r) => isOverdue(r, now)).map((r) => r.balance_due)),
  }
  const canCreate = can(grants, 'expenses', 'create')
  const newButton = canCreate ? (
    <Link to="/b/$businessId/expenses/new" params={{ businessId }} className={buttonClasses({ size: 'sm' })}>
      {t('expenses.new')}
    </Link>
  ) : undefined

  return (
    <>
      <TopBar
        title={<Breadcrumb items={[t('nav.expenses')]} />}
        actions={
          <>
            {range.from ? (
              <DateRangePicker value={range} onChange={(r) => void navigate({ search: (s) => ({ ...s, ...r }) })} />
            ) : (
              <Button variant="secondary" size="sm" label={t('expenses.status.anyDate')} onClick={() => void navigate({ search: (s) => ({ ...s, ...withMonthDefault({}) }) })} />
            )}
            {newButton}
          </>
        }
      />
      <PageContent>
        <PageHeading title={t('nav.expenses')} subtitle={t('expenses.subtitle')} />
        <ExpenseTabs businessId={businessId} />
        <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
          <Stat label={t('expenses.stat.period')} value={stats.spent} loading={list.isPending} />
          <Stat label={t('expenses.stat.unpaid')} value={stats.unpaid} loading={list.isPending} />
          <Stat label={t('expenses.stat.overdue')} value={stats.overdue} loading={list.isPending} tone={(toCents(stats.overdue) ?? 0n) > 0n ? 'text-negative' : undefined} />
        </div>
        <div className="flex flex-wrap items-end justify-between gap-3">
          <Tabs
            className="border-b-0"
            value={status}
            onChange={(v) => void navigate({ search: (s) => ({ ...s, status: v || undefined }), replace: true })}
            options={FILTERS.map((f) => ({ value: f, label: t(filterLabel[f]) }))}
          />
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void navigate({ search: (s) => ({ ...s, q: q.trim() || undefined }), replace: true })
            }}
          >
            <SearchField className="w-72" shortcut="" placeholder={t('expenses.search')} value={q} onChange={(e) => setQ(e.target.value)} onBlur={() => void navigate({ search: (s) => ({ ...s, q: q.trim() || undefined }), replace: true })} />
          </form>
        </div>
        <div className="overflow-x-auto rounded-[10px] border border-border">
          {list.isPending ? (
            <PageSpinner />
          ) : list.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            status || search.q ? <EmptyState title={t('expenses.emptyFiltered')} /> : <EmptyState title={t('expenses.empty')} description={t('expenses.emptyBody')} action={newButton} />
          ) : (
            <Table className="min-w-[900px]">
              <THead>
                <tr>
                  <TH className="w-32">{t('expenses.col.number')}</TH>
                  <TH className="w-28">{t('expenses.col.date')}</TH>
                  <TH>{t('expenses.col.payee')}</TH>
                  <TH>{t('expenses.col.category')}</TH>
                  <TH className="w-28">{t('expenses.col.due')}</TH>
                  <TH className="w-32">{t('expenses.col.status')}</TH>
                  <TH align="right" className="w-36">
                    {t('expenses.col.total')}
                  </TH>
                  <TH align="right" className="w-36">
                    {t('expenses.col.balance')}
                  </TH>
                </tr>
              </THead>
              <TBody>
                {rows.map((r) => (
                  <TR key={r.id} onClick={() => void navigate({ to: '/b/$businessId/expenses/$expenseId', params: { businessId, expenseId: r.id } })}>
                    <TD mono muted>
                      {r.number}
                    </TD>
                    <TD muted className="text-[13px]">
                      {formatDate(r.date, locale, 'short')}
                    </TD>
                    <TD className="text-[13px]">
                      <span className="block max-w-[240px] truncate">{r.contact_name || <span className="text-ink-faint">{t('expenses.noPayee')}</span>}</span>
                      {r.memo && <span className="block max-w-[240px] truncate text-[12px] text-ink-faint">{r.memo}</span>}
                    </TD>
                    <TD muted className="text-[13px]">
                      <span className="block max-w-[220px] truncate">{r.category}</span>
                    </TD>
                    <TD muted className="text-[13px]">
                      {r.due_date ? formatDate(r.due_date, locale, 'short') : '—'}
                    </TD>
                    <TD>
                      <ExpenseStatusBadge status={r.status} dueDate={r.due_date} />
                    </TD>
                    <TD align="right" mono>
                      <Amount value={r.total} symbol={false} />
                    </TD>
                    <TD align="right" mono muted>
                      {r.status === 'void' ? '—' : <Amount value={r.balance_due} symbol={false} />}
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </div>
      </PageContent>
    </>
  )
}

function Stat({ label, value, loading, tone }: { label: string; value: string; loading?: boolean; tone?: string }) {
  return (
    <div className="flex flex-col gap-1 rounded-[10px] border border-border px-5 py-4">
      <p className="text-[12px] text-ink-faint">{label}</p>
      <p className={cx('font-mono text-[20px] leading-7 font-semibold text-ink', tone)}>{loading ? '…' : formatIDR(value)}</p>
    </div>
  )
}
