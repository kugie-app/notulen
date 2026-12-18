import { Menu, MenuButton, MenuItem, MenuItems } from '@headlessui/react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import {
  ActionItem,
  Badge,
  BreakdownRow,
  Button,
  Card,
  EmptyState,
  formatIDR,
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
import { accountName } from '../../../lib/ledger'
import { useDashboardActions, useLedgerSummary, useRecentInvoices, useVatEstimate } from '../../../lib/dashboard'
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
  const ledgerOk = can(business?.grants, 'ledger')
  const { summary, isPending } = useLedgerSummary(businessId)
  const actions = useDashboardActions(businessId)
  const invoices = useRecentInvoices(businessId)
  const vat = useVatEstimate(businessId)
  const [period, setPeriod] = useState<'month' | 'quarter' | 'year'>('month')
  const [cashView, setCashView] = useState<'total' | 'breakdown'>('total')
  const firstName = me?.user.name.split(' ')[0] ?? ''

  const total = toCents(summary.cash) ?? 0n
  const value = (v: string) => (ledgerOk ? (isPending ? '…' : formatIDR(v)) : '–')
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
            {/* TODO(reports): period drives P&L figures once period reports exist. */}
            <SegmentedControl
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
                  <Link to="/b/$businessId/sales" params={{ businessId }} className="rounded-[6px] px-2.5 py-2 text-[13px] text-ink data-[focus]:bg-raised">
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
            value={value(summary.cash)}
            loading={isPending}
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
          <StatCard label={t('dashboard.receivable')} value={value(summary.receivable)} loading={isPending} icon={icons.receivable} note={t('dashboard.asOfToday')} action={ledgerOk ? open('/b/$businessId/accounting/accounts') : undefined} />
          <StatCard label={t('dashboard.payable')} value={value(summary.payable)} loading={isPending} icon={icons.payable} upIsGood={false} note={t('dashboard.asOfToday')} action={ledgerOk ? open('/b/$businessId/accounting/accounts') : undefined} />
          <StatCard label={t('dashboard.profit')} value={value(summary.profit)} loading={isPending} icon={icons.profit} note={t('dashboard.profit.note')} action={ledgerOk ? open('/b/$businessId/accounting/accounts') : undefined} />
        </div>

        <div className="flex gap-6">
          <section className="flex min-h-[260px] flex-1 flex-col justify-between gap-5 rounded-[10px] border border-border p-5">
            <div className="flex flex-col gap-1">
              <p className="text-[12px] text-ink-dim">{t('dashboard.cashflow.title')}</p>
              <p className="text-[20px] font-semibold tracking-[-0.02em] text-ink">–</p>
            </div>
            <EmptyState className="flex-1 py-6" title={t('dashboard.cashflow.empty')} description={t('dashboard.cashflow.emptyBody')} />
          </section>
          <Card title={t('nav.actions')} meta={actions.items.length ? String(actions.items.length) : ''} className="w-[360px] shrink-0">
            {actions.items.length === 0 ? (
              <EmptyState className="py-8" title={t('dashboard.actions.empty')} description={t('dashboard.actions.emptyBody')} />
            ) : (
              actions.items.map((a, i) => <ActionItem key={a.key} title={a.title} detail={a.detail} action={a.action} tone={a.tone} last={i === actions.items.length - 1} />)
            )}
          </Card>
        </div>

        <div className="flex gap-6">
          <Card
            className="flex-1"
            title={t('dashboard.invoices.title')}
            meta={
              <Link to="/b/$businessId/sales" params={{ businessId }} className="hover:text-ink">
                {t('common.seeAll')}
              </Link>
            }
          >
            <InvoiceTableHeader number={t('invoice.number')} customer={t('invoice.customer')} due={t('invoice.due')} status={t('invoice.status')} amount={t('invoice.amount')} />
            {invoices.items.length === 0 ? (
              <EmptyState className="py-8" title={t('dashboard.invoices.empty')} description={t('dashboard.invoices.emptyBody')} />
            ) : (
              invoices.items.map((inv, i) => (
                <InvoiceRow key={inv.id} number={inv.number} customer={inv.customer} due={inv.due} overdue={inv.overdue} amount={formatIDR(inv.amount)} status={<Badge status={inv.status} />} last={i === invoices.items.length - 1} />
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
