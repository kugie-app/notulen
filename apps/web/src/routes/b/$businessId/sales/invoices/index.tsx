import { useMemo, useRef, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { buttonClasses, FloatingCard, formatIDR, HoverPreview, InvoiceRow, InvoiceTableHeader, PageContent, PreviewRow, sumAmounts, Tabs, TopBar } from '@notulen/ui'
import { cleanSearch, HeadFigure, InvoiceStatusBadge, listSearch, ListShell, SalesListFilters } from '../../../../../components/SalesShared'
import { useDebounced } from '../../../../../components/SalesTotals'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'
import { INVOICE_TABS, matchesInvoiceTab, useClaims, useInvoices, type InvoiceRow as Row, type InvoiceTab } from '../../../../../lib/sales'

type Search = ReturnType<typeof listSearch> & { tab?: InvoiceTab }

export const Route = createFileRoute('/b/$businessId/sales/invoices/')({
  validateSearch: (s: Record<string, unknown>): Search => ({
    ...listSearch(s),
    tab: INVOICE_TABS.includes(s.tab as InvoiceTab) && s.tab !== 'all' ? (s.tab as InvoiceTab) : undefined,
  }),
  component: InvoicesPage,
})

function InvoicesPage() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const tab = search.tab ?? 'all'
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const q = useDebounced(search.q ?? '', 250)
  const list = useInvoices(businessId, { q, contact_id: search.contact_id, from: search.from, to: search.to })
  const claims = useClaims(businessId, 'pending')
  const all = useMemo(() => list.data ?? [], [list.data])
  const rows = useMemo(() => all.filter((r) => matchesInvoiceTab(r.status, tab)), [all, tab])
  const open = all.filter((r) => ['unpaid', 'partial', 'overdue', 'awaiting_bank'].includes(r.status))
  const overdue = all.filter((r) => r.status === 'overdue')
  const drafts = all.filter((r) => r.status === 'draft')
  const pendingClaims = claims.data ?? []
  const setSearch = (patch: Partial<Search>) => void navigate({ search: (s) => cleanSearch({ ...s, ...patch }), replace: true })

  return (
    <>
      <TopBar
        title={t('sales.invoices')}
        actions={
          <>
            <Link to="/b/$businessId/reports/$reportKey" params={{ businessId, reportKey: 'sales-invoices' }} className={buttonClasses({ variant: 'secondary', size: 'sm' })}>
              {t('sales.export')}
            </Link>
            {can(grants, 'sales', 'create') && (
              <Link to="/b/$businessId/sales/invoices/new" params={{ businessId }} className={buttonClasses({ size: 'sm' })}>
                {t('sales.invoice.new')}
              </Link>
            )}
          </>
        }
      />
      <PageContent>
        <div className="flex flex-wrap gap-12">
          <HeadFigure label={t('sales.head.unpaid')}>{formatIDR(sumAmounts(open.map((r) => r.balance)))}</HeadFigure>
          <HeadFigure label={t('sales.head.overdue')} tone={overdue.length ? 'negative' : undefined}>
            {formatIDR(sumAmounts(overdue.map((r) => r.balance)))}
          </HeadFigure>
          <HeadFigure label={t('sales.head.draft')}>{formatIDR(sumAmounts(drafts.map((r) => r.total)))}</HeadFigure>
        </div>
        {pendingClaims.length > 0 && (
          <Link to="/b/$businessId/sales/claims" params={{ businessId }} className="flex items-center gap-3 rounded-[10px] border border-border bg-canvas px-4 py-3 text-[14px] text-ink hover:border-border-strong">
            <span className="size-2.5 shrink-0 rounded-[2px] border border-ink bg-highlight" aria-hidden />
            <span className="flex-1">
              {pendingClaims.length === 1
                ? t('sales.claim.banner', { customer: pendingClaims[0]!.contact_name, number: pendingClaims[0]!.invoice_number })
                : t('sales.claim.bannerMany', { n: pendingClaims.length })}
            </span>
            <span className="text-[13px] font-medium">{t('sales.claim.review')} →</span>
          </Link>
        )}
        <Tabs
          value={tab}
          onChange={(v) => setSearch({ tab: v === 'all' ? undefined : v })}
          options={INVOICE_TABS.map((s) => ({ value: s, label: t(`sales.tab.${s}`), count: list.data ? all.filter((r) => matchesInvoiceTab(r.status, s)).length : undefined }))}
        />
        <SalesListFilters
          businessId={businessId}
          value={{ q: search.q ?? '', contact_id: search.contact_id, from: search.from, to: search.to }}
          onChange={(v) => setSearch({ q: v.q || undefined, contact_id: v.contact_id, from: v.from, to: v.to })}
          placeholder={t('sales.filter.searchInvoices')}
        />
        <ListShell
          pending={list.isPending}
          error={list.error}
          empty={rows.length === 0}
          emptyTitle={all.length === 0 && !search.q && !search.contact_id ? t('sales.invoice.empty') : t('sales.emptyFiltered')}
          emptyBody={all.length === 0 && !search.q ? t('sales.invoice.emptyBody') : undefined}
          action={
            all.length === 0 && can(grants, 'sales', 'create') ? (
              <Link to="/b/$businessId/sales/invoices/new" params={{ businessId }} className={buttonClasses({ size: 'sm' })}>
                {t('sales.invoice.new')}
              </Link>
            ) : undefined
          }
        >
          <InvoiceTableHeader number={t('invoice.number')} customer={t('invoice.customer')} due={t('invoice.due')} status={t('invoice.status')} amount={t('invoice.amount')} />
          {rows.map((r, i) => (
            <HoverRow key={r.id} row={r} last={i === rows.length - 1} onOpen={() => void navigate({ to: '/b/$businessId/sales/invoices/$invoiceId', params: { businessId, invoiceId: r.id } })} locale={locale} />
          ))}
          <div className="flex justify-between border-t border-border bg-canvas px-5 py-2.5 text-[13px] text-ink-dim">
            <span>{t('sales.list.count', { n: rows.length })}</span>
            <span className="font-mono text-ink">{formatIDR(sumAmounts(rows.map((r) => r.total)))}</span>
          </div>
        </ListShell>
      </PageContent>
    </>
  )
}

/** An invoice row that shows a HoverPreview (Paper) after a short pause. */
function HoverRow({ row: r, last, onOpen, locale }: { row: Row; last: boolean; onOpen: () => void; locale: 'id' | 'en' }) {
  const t = useT()
  const [show, setShow] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const anchor = useRef<HTMLDivElement>(null)
  const enter = () => {
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setShow(true), 450)
  }
  const leave = () => {
    clearTimeout(timer.current)
    setShow(false)
  }
  return (
    <div ref={anchor} onMouseEnter={enter} onMouseLeave={leave}>
      <InvoiceRow
        number={<span title={r.number}>{r.number}</span>}
        customer={r.contact_name}
        due={r.status === 'draft' ? '–' : formatDate(r.due_date, locale, 'short')}
        overdue={r.status === 'overdue'}
        status={<InvoiceStatusBadge status={r.status} />}
        amount={formatIDR(r.total)}
        last={last}
        onClick={onOpen}
      />
      <FloatingCard anchor={anchor} open={show} offsetX={180}>
        {(side) => (
          <HoverPreview caret={side === 'bottom' ? 'top' : 'bottom'} title={`${r.number} · ${r.contact_name}`} summary={t('sales.preview.dates', { date: formatDate(r.date, locale), due: formatDate(r.due_date, locale) })}>
            <PreviewRow name={t('sales.totals.total')} amount={formatIDR(r.total)} />
            <PreviewRow name={t('sales.totals.paid')} amount={formatIDR(r.paid_amount)} />
            <PreviewRow name={t('sales.totals.balance')} reference={r.status === 'overdue' ? t('sales.status.overdue') : undefined} late={r.status === 'overdue'} amount={formatIDR(r.balance)} />
            {r.faktur_number && <PreviewRow name={t('sales.field.fakturNumber')} amount={<span className="font-normal">{r.faktur_number}</span>} />}
          </HoverPreview>
        )}
      </FloatingCard>
    </div>
  )
}
