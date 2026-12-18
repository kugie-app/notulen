import { Menu, MenuButton, MenuItem, MenuItems } from '@headlessui/react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import {
  ActionItem,
  Badge,
  BreakdownRow,
  Button,
  Card,
  EmptyState,
  formatIDR,
  formatIDRShort,
  sumAmounts,
  InvoiceRow,
  InvoiceTableHeader,
  OpenArrow,
  PageContent,
  SegmentedControl,
  StatCard,
  toCents,
  TopBar,
  TotalRow,
} from '@notulen/ui'
import { ReceivablesAction } from '../../../components/SalesDashboard'
import { TrendChart } from '../../../components/TrendChart'
import { useDepreciationDue } from '../../../lib/assets'
import { accountName } from '../../../lib/ledger'
import { percentChange, periodTotals, useDashboardActions, useExecutiveSummary, useLedgerSummary, useRecentInvoices, useVatEstimate, type DashboardPeriod } from '../../../lib/dashboard'
import { can } from '../../../lib/grants'
import { useBusiness, useMe } from '../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/')({ component: Dashboard })

const icons = {
  cash: (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden>
      <path d="M2.5 6.5L8 3l5.5 3.5M3.5 13h9M4.5 7.5v4M8 7.5v4M11.5 7.5v4" stroke="#191E27" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  ),
  receivable: (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden>
      <path d="M4 2.5h6l2.5 2.5v8.5H4zM6 8h4.5M6 10.5h3" stroke="#191E27" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  ),
  payable: (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden>
      <path d="M3.5 2.5h9v11l-2-1.2-1.5 1.2-1.5-1.2-1.5 1.2-1.5-1.2-1 1.2z" stroke="#191E27" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  ),
  profit: (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden>
      <path d="M2.5 11.5l4-4 2.5 2.5 4.5-5M10 5h3.5v3.5" stroke="#191E27" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  ),
}

function greetingKey(h: number) {
  return h < 11 ? 'dashboard.greeting.morning' : h < 15 ? 'dashboard.greeting.day' : h < 18 ? 'dashboard.greeting.afternoon' : 'dashboard.greeting.evening'
}

function Dashboard() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const me = useMe().data
  const business = useBusiness(businessId).data
  const navigate = useNavigate()
  const ledgerOk = can(business?.grants, 'ledger')
  const reportsOk = can(business?.grants, 'reports')
  const assetsOk = can(business?.grants, 'assets')
  const { summary, isPending } = useLedgerSummary(businessId)
  // The executive summary (reports:view) gives period figures and the 12-month series; GET /accounts covers members without it.
  const exec = useExecutiveSummary(businessId, reportsOk)
  const ex = exec.data
  const due = useDepreciationDue(businessId, '', assetsOk && can(business?.grants, 'assets', 'create'))
  const moduleActions = useDashboardActions(businessId)
  // TODO(sales, purchases, bank): their action items come from useDashboardActions.
  const dueAssets = due.data?.assets ?? []
  const actions = {
    items: [
      ...moduleActions.items.map((a) => ({ ...a, onAction: undefined as (() => void) | undefined })),
      ...(dueAssets.length > 0
        ? [
            {
              key: 'depreciation',
              title: t('dashboard.depreciationDue', { n: dueAssets.length }),
              detail: formatIDR(sumAmounts(dueAssets.map((a) => a.amount))),
              action: t('dashboard.depreciationDue.action'),
              tone: 'warning' as const,
              onAction: () => void navigate({ to: '/b/$businessId/assets', params: { businessId }, search: { run: '1' } }),
            },
          ]
        : []),
    ],
  }
  const invoices = useRecentInvoices(businessId)
  const vat = useVatEstimate(businessId)
  const [period, setPeriod] = useState<DashboardPeriod>('month')
  const [cashView, setCashView] = useState<'total' | 'breakdown'>('total')
  const firstName = me?.user.name.split(' ')[0] ?? ''

  const cash = ex?.cash_bank ?? summary.cash
  const receivable = ex?.receivables ?? summary.receivable
  const payable = ex?.payables ?? summary.payable
  const loading = reportsOk ? exec.isPending : isPending
  const canSee = ledgerOk || reportsOk
  const total = toCents(cash) ?? 0n
  const value = (v: string) => (canSee ? (loading ? '…' : formatIDR(v)) : '–')
  const totals = ex ? periodTotals(ex.series, period, ex.as_of) : null
  const change = totals?.previous ? percentChange(totals.current.profit, totals.previous.profit) : null
  const periodNote = t(period === 'month' ? 'dashboard.thisMonth' : period === 'quarter' ? 'dashboard.thisQuarter' : 'dashboard.thisYear')
  const series = ex?.series ?? []
  const latest = series[series.length - 1]
  const open = (to: '/b/$businessId/accounting/accounts') => (
    <Link to={to} params={{ businessId }} aria-label={t('common.open')}>
      <OpenArrow />
    </Link>
  )

  return (
    <>
      <TopBar
        title={t('nav.dashboard')}
        actions={
          <>
            <SegmentedControl<DashboardPeriod>
              size="sm"
              aria-label={t('dashboard.period')}
              value={period}
              onChange={setPeriod}
              options={[
                { value: 'month', label: t('dashboard.period.month') },
                { value: 'quarter', label: t('dashboard.period.quarter') },
                { value: 'year', label: t('dashboard.period.year') },
              ]}
            />
            <Menu>
              <MenuButton as={Button} size="sm" label={t('dashboard.create')} />
              <MenuItems anchor="bottom end" className="z-50 flex w-52 flex-col rounded-[10px] border border-border bg-surface p-1.5 font-sans shadow-[var(--shadow-pop)] outline-none [--anchor-gap:4px]">
                {can(business?.grants, 'ledger', 'create') && (
                  <MenuItem>
                    <Link to="/b/$businessId/accounting/journals/new" params={{ businessId }} className="rounded-[6px] px-2.5 py-2 text-[13px] text-ink data-[focus]:bg-raised">
                      {t('journal.new')}
                    </Link>
                  </MenuItem>
                )}
                <MenuItem>
                  <Link to="/b/$businessId/sales/invoices/new" params={{ businessId }} className="rounded-[6px] px-2.5 py-2 text-[13px] text-ink data-[focus]:bg-raised">
                    {t('dashboard.create.invoice')}
                  </Link>
                </MenuItem>
              </MenuItems>
            </Menu>
          </>
        }
      />
      <PageContent>
        <div className="flex items-baseline justify-between">
          <p className="text-[24px] leading-[30px] font-semibold tracking-[-0.02em] text-ink">{t(greetingKey(new Date().getHours()), { name: firstName })}</p>
          <p className="text-[12px] text-ink-faint">{business?.name}</p>
        </div>

        <div className="flex gap-4">
          <StatCard
            label={t('dashboard.cash')}
            value={value(cash)}
            loading={canSee && loading}
            icon={icons.cash}
            view={cashView}
            note={t('dashboard.asOfToday')}
            action={
              <SegmentedControl
                size="sm"
                value={cashView}
                onChange={setCashView}
                options={[
                  { value: 'total', label: t('dashboard.view.total') },
                  { value: 'breakdown', label: t('dashboard.view.breakdown') },
                ]}
              />
            }
            breakdown={
              summary.cashAccounts.length === 0 ? (
                <p className="text-[12px] text-ink-faint">{t('dashboard.cash.none')}</p>
              ) : (
                summary.cashAccounts.map((a) => {
                  const c = toCents(a.balance) ?? 0n
                  const share = total > 0n ? Number((c * 100n) / total) : 0
                  return <BreakdownRow key={a.id} name={accountName(a, locale)} detail={a.bank_account_number ? `••${a.bank_account_number.slice(-4)}` : a.code} amount={formatIDR(a.balance)} share={share} />
                })
              )
            }
          />
          <StatCard label={t('dashboard.receivable')} value={value(receivable)} loading={canSee && loading} icon={icons.receivable} note={t('dashboard.asOfToday')} action={can(business?.grants, 'sales') ? <ReceivablesAction businessId={businessId} /> : ledgerOk ? open('/b/$businessId/accounting/accounts') : undefined} />
          <StatCard label={t('dashboard.payable')} value={value(payable)} loading={canSee && loading} icon={icons.payable} upIsGood={false} note={t('dashboard.asOfToday')} action={ledgerOk ? open('/b/$businessId/accounting/accounts') : undefined} />
          {totals ? (
            <StatCard
              label={t('dashboard.profitPeriod')}
              value={value(totals.current.profit)}
              icon={icons.profit}
              trend={change?.trend ?? 'none'}
              change={change ? `${Math.abs(change.pct).toLocaleString(locale === 'id' ? 'id-ID' : 'en-US')}%` : undefined}
              note={change ? t(period === 'month' ? 'dashboard.vsLastMonth' : 'dashboard.vsLastQuarter') : periodNote}
              compare={t('dashboard.incomeExpenses', { income: formatIDRShort(totals.current.income, locale), expenses: formatIDRShort(totals.current.expenses, locale) })}
              points={series.map((m) => Number(m.profit))}
              action={
                <Link to="/b/$businessId/reports/$reportKey" params={{ businessId, reportKey: 'profit-loss' }} aria-label={t('common.open')}>
                  <OpenArrow />
                </Link>
              }
            />
          ) : (
            <StatCard label={t('dashboard.profit')} value={value(summary.profit)} loading={ledgerOk && isPending} icon={icons.profit} note={t('dashboard.profit.note')} action={ledgerOk ? open('/b/$businessId/accounting/accounts') : undefined} />
          )}
        </div>

        <div className="flex gap-6">
          <section className="flex min-h-[260px] min-w-0 flex-1 flex-col justify-between gap-5 rounded-[10px] border border-border p-5">
            <div className="flex flex-wrap items-end justify-between gap-3">
              <div className="flex flex-col gap-1">
                <p className="text-[13px] text-ink-dim">{t('dashboard.trend.title')}</p>
                <p className="text-[24px] font-semibold tracking-[-0.02em] text-ink">
                  {latest ? formatIDRShort(latest.income, locale) : '–'}{' '}
                  {latest && <span className="text-[14px] font-normal text-ink-faint">{t('dashboard.trend.incomeIn', { month: formatDate(`${latest.month}-01`, locale, 'monthYear') })}</span>}
                </p>
              </div>
              {latest && (
                <div className="flex items-center gap-4 text-[12px]">
                  <span className="flex items-center gap-1.5 text-ink">
                    <span className="h-[2px] w-3 bg-[#1C1B18]" aria-hidden />
                    {t('dashboard.trend.income')}
                  </span>
                  <span className="flex items-center gap-1.5 text-ink-faint">
                    <span className="h-[2px] w-3 bg-[#B9BDC5]" aria-hidden />
                    {t('dashboard.trend.expenses')} {formatIDRShort(latest.expenses, locale)}
                  </span>
                </div>
              )}
            </div>
            {!reportsOk ? (
              <EmptyState className="flex-1 py-6" title={t('dashboard.trend.noAccess')} />
            ) : exec.isPending ? (
              <div className="h-[192px] animate-pulse rounded-[8px] bg-raised" />
            ) : exec.error ? (
              <EmptyState className="flex-1 py-6" title={t('error.title')} description={t('error.loadFailed')} />
            ) : series.every((m) => (toCents(m.income) ?? 0n) === 0n && (toCents(m.expenses) ?? 0n) === 0n) ? (
              <EmptyState className="flex-1 py-6" title={t('dashboard.trend.empty')} description={t('dashboard.trend.emptyBody')} />
            ) : (
              <TrendChart points={series.map((m) => ({ month: m.month, a: m.income, b: m.expenses }))} labelA={t('dashboard.trend.income')} labelB={t('dashboard.trend.expenses')} locale={locale} />
            )}
          </section>
          <Card title={t('nav.actions')} meta={actions.items.length ? String(actions.items.length) : ''} className="w-[360px] shrink-0">
            {actions.items.length === 0 ? (
              <EmptyState className="py-8" title={t('dashboard.actions.empty')} description={t('dashboard.actions.emptyBody')} />
            ) : (
              actions.items.map((a, i) => <ActionItem key={a.key} title={a.title} detail={a.detail} action={a.action} onAction={a.onAction} tone={a.tone} last={i === actions.items.length - 1} />)
            )}
          </Card>
        </div>

        <div className="flex gap-6">
          <Card
            className="flex-1"
            title={t('dashboard.invoices.title')}
            meta={
              <Link to="/b/$businessId/sales/invoices" params={{ businessId }} className="hover:text-ink">
                {t('common.seeAll')}
              </Link>
            }
          >
            <InvoiceTableHeader number={t('invoice.number')} customer={t('invoice.customer')} due={t('invoice.due')} status={t('invoice.status')} amount={t('invoice.amount')} />
            {invoices.items.length === 0 ? (
              <EmptyState className="py-8" title={t('dashboard.invoices.empty')} description={t('dashboard.invoices.emptyBody')} />
            ) : (
              invoices.items.map((inv, i) => (
                <InvoiceRow
                  key={inv.id}
                  number={
                    <span className="block truncate" title={inv.number}>
                      {inv.number}
                    </span>
                  }
                  customer={inv.customer}
                  due={inv.status === 'draft' ? '–' : formatDate(inv.due, locale, 'short')}
                  overdue={inv.overdue}
                  amount={formatIDR(inv.amount)}
                  status={<Badge status={inv.status} label={inv.status === 'claimed' ? t('sales.status.awaiting_bank') : undefined} />}
                  last={i === invoices.items.length - 1}
                  onClick={() => void navigate({ to: '/b/$businessId/sales/invoices/$invoiceId', params: { businessId, invoiceId: inv.id } })}
                />
              ))
            )}
          </Card>
          <Card title={t('dashboard.vat.title')} meta={t('dashboard.vat.estimate')} padded className="w-[360px] shrink-0">
            {vat ? (
              <>
                <TotalRow label={t('dashboard.vat.output')} value={formatIDR(vat.output)} />
                <TotalRow label={t('dashboard.vat.input')} value={formatIDR(vat.input, { signed: false })} />
                <TotalRow label={t('dashboard.vat.payable')} value={formatIDR(vat.payable)} emphasis />
              </>
            ) : (
              <p className="py-4 text-[13px] leading-[18px] text-ink-dim">{business?.is_pkp ? t('dashboard.vat.empty') : t('dashboard.vat.notPkp')}</p>
            )}
          </Card>
        </div>
      </PageContent>
    </>
  )
}
