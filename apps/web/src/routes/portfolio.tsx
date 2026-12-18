import { createFileRoute, Link } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, EmptyState, PageContent, PageHeading, PageSpinner, SearchField, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { errorMessage } from '../lib/errors'
import { formatPeriod, usePortfolio, type PortfolioRow } from '../lib/imports'
import { lastBusiness, requireMe } from '../lib/session'

export const Route = createFileRoute('/portfolio')({
  beforeLoad: async ({ context, location }) => {
    const me = await requireMe(context.queryClient, location.href)
    return { me }
  },
  component: Portfolio,
})

/** The accountant's multi-client view: every business the user belongs to, with the figures scanned first. */
function Portfolio() {
  const t = useT()
  const { locale } = useLocale()
  const { me } = Route.useRouteContext()
  const q = usePortfolio()
  const [query, setQuery] = useState('')
  const back = lastBusiness(me)
  const needle = query.trim().toLowerCase()
  const rows = (q.data ?? []).filter((b) => !needle || b.name.toLowerCase().includes(needle))
  const dash = <span className="text-ink-faint">–</span>
  const money = (v: string | null) => (v === null ? dash : <Amount value={v} colorNegative />)

  return (
    <div className="flex min-h-screen flex-col bg-surface">
      <TopBar
        title={t('portfolio.title')}
        actions={
          back && (
            <Link to="/b/$businessId" params={{ businessId: back }} className="text-[13px] text-ink-dim hover:text-ink">
              {t('portfolio.back')}
            </Link>
          )
        }
      />
      <PageContent>
        <PageHeading
          title={t('portfolio.heading')}
          subtitle={t('portfolio.subtitle', { count: q.data?.length ?? 0 })}
          actions={(q.data?.length ?? 0) > 6 && <SearchField className="w-72" shortcut="" placeholder={t('portfolio.search')} value={query} onChange={(e) => setQuery(e.target.value)} />}
        />
        <div className="overflow-x-auto rounded-[10px] border border-border">
          {q.isPending ? (
            <PageSpinner />
          ) : q.error ? (
            <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
          ) : rows.length === 0 ? (
            <EmptyState title={t('portfolio.empty')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH>{t('portfolio.col.business')}</TH>
                  <TH align="right">{t('portfolio.col.cash')}</TH>
                  <TH align="right">{t('portfolio.col.receivables')}</TH>
                  <TH align="right">{t('portfolio.col.payables')}</TH>
                  <TH align="right">{t('portfolio.col.overdue')}</TH>
                  <TH align="right">{t('portfolio.col.actions')}</TH>
                  <TH>{t('portfolio.col.vat')}</TH>
                  <TH>{t('portfolio.col.lock')}</TH>
                </tr>
              </THead>
              <TBody>
                {rows.map((b) => (
                  <TR key={b.business_id}>
                    <TD>
                      <Link to="/b/$businessId" params={{ businessId: b.business_id }} className="block hover:underline">
                        <span className="text-[14px] font-medium text-ink">{b.name}</span>
                      </Link>
                      <p className="text-[12px] text-ink-faint">
                        {t(`role.${b.role as 'owner'}`)} · {b.plan === 'pro' ? t('plan.pro') : t('plan.free')}
                      </p>
                    </TD>
                    <TD align="right">{money(b.cash_bank)}</TD>
                    <TD align="right">{money(b.receivables)}</TD>
                    <TD align="right">{money(b.payables)}</TD>
                    <TD align="right">
                      <Overdue row={b} />
                    </TD>
                    <TD align="right">
                      {b.open_actions > 0 ? (
                        <Link to="/b/$businessId/actions" params={{ businessId: b.business_id }} className="font-mono text-[13px] text-ink hover:underline">
                          {b.open_actions}
                        </Link>
                      ) : (
                        <span className="font-mono text-[13px] text-ink-faint">0</span>
                      )}
                    </TD>
                    <TD muted className="text-[13px] whitespace-nowrap">
                      {b.last_vat_period_closed ? formatPeriod(b.last_vat_period_closed, locale) : dash}
                    </TD>
                    <TD muted className="text-[13px] whitespace-nowrap">
                      {b.lock_date ? formatDate(b.lock_date, locale) : dash}
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </div>
        <p className="mt-3 text-[12px] text-ink-faint">{t('portfolio.note')}</p>
      </PageContent>
    </div>
  )
}

function Overdue({ row }: { row: PortfolioRow }) {
  const t = useT()
  if (row.overdue_invoices === null && row.overdue_bills === null) return <span className="text-ink-faint">–</span>
  if (row.overdue_count === 0) return <span className="font-mono text-[13px] text-ink-faint">0</span>
  return (
    <span className="flex flex-col items-end">
      <Badge tone="negative">{row.overdue_count}</Badge>
      <span className="mt-0.5 text-[11px] whitespace-nowrap text-ink-faint">
        {t('portfolio.overdue.detail', { invoices: row.overdue_invoices ?? 0, bills: row.overdue_bills ?? 0 })}
      </span>
    </span>
  )
}
