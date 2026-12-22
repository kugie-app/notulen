import { useMemo, useRef, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { buttonClasses, FloatingCard, formatIDR, HoverPreview, InvoiceRow, InvoiceTableHeader, PageContent, PreviewRow, sumAmounts, Tabs, TopBar } from '@notulen/ui'
import { cleanSearch, HeadFigure, InvoiceStatusBadge, listSearch, ListShell, SalesListFilters } from '../../../../../components/SalesShared'
import { useDebounced } from '../../../../../components/SalesTotals'
import { BulkDialog, type BulkItem, type BulkJob } from '../../../../../components/BulkDialog'
import { RowCheck, RowControl, RowMenu, SelectionBar, type BulkAction, type RowAction } from '../../../../../components/RowMenu'
import { api, biz, newIdempotencyKey } from '../../../../../lib/api'
import { sameContact } from '../../../../../lib/bulk'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'
import { INVOICE_TABS, matchesInvoiceTab, salesKeys, useClaims, useInvoices, type InvoiceRow as Row, type InvoiceTab } from '../../../../../lib/sales'

type Search = ReturnType<typeof listSearch> & { tab?: InvoiceTab }

export const Route = createFileRoute('/b/$businessId/sales/invoices/')({
  validateSearch: (s: Record<string, unknown>): Search => ({
    ...listSearch(s),
    tab: INVOICE_TABS.includes(s.tab as InvoiceTab) && s.tab !== 'all' ? (s.tab as InvoiceTab) : undefined,
  }),
  component: InvoicesPage,
})

const OPEN = ['unpaid', 'partial', 'overdue', 'awaiting_bank']
const isOpen = (r: Row) => OPEN.includes(r.status)
const isDraft = (r: Row) => r.status === 'draft'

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
  const open = all.filter(isOpen)
  const overdue = all.filter((r) => r.status === 'overdue')
  const drafts = all.filter((r) => r.status === 'draft')
  const pendingClaims = claims.data ?? []
  const canCreate = can(grants, 'sales', 'create')
  const canEdit = can(grants, 'sales', 'edit')
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set())
  const [job, setJob] = useState<BulkJob | null>(null)
  // Only rows in view count: a filter must not leave hidden rows selected.
  const picked = rows.filter((r) => ticked.has(r.id))
  const tick = (ids: string[], on: boolean) =>
    setTicked((s) => {
      const next = new Set(s)
      for (const id of ids) if (on) next.add(id)
      else next.delete(id)
      return next
    })

  const start = (kind: 'post' | 'send' | 'remind', list: Row[]) => {
    const n = list.length
    const call = (x: BulkItem, body: unknown) => api.post(biz(businessId, `/sales/invoices/${x.id}/${kind}`), body, { idempotencyKey: newIdempotencyKey() })
    setJob({
      title: n === 1 ? t(`bulk.${kind}.titleOne`, { number: list[0]?.number ?? '' }) : t(`bulk.${kind}.title`, { n }),
      body: t(`bulk.${kind}.body`),
      confirm: t(kind === 'post' ? 'sales.invoice.post' : kind === 'send' ? 'sales.send.button' : 'sales.remind.button'),
      items: list.map((r) => ({ id: r.id, number: r.number, contact: r.contact_name })),
      run: (x) => call(x, kind === 'send' ? { to: [], cc: [], subject: '', message: '', attach_pdf: true } : {}),
    })
  }
  const pay = (list: Row[]) => void navigate({ to: '/b/$businessId/sales/payments/new', params: { businessId }, search: { contact_id: list[0]?.contact_id, invoice_ids: list.map((r) => r.id).join(',') } })

  const rowActions = (r: Row): RowAction[] => {
    const params = { businessId, invoiceId: r.id }
    return [
      ...(isDraft(r) && canEdit ? [{ label: t('sales.invoice.post'), go: () => start('post', [r]) }] : []),
      ...(isOpen(r) && canCreate ? [{ label: t('sales.payment.record'), go: () => pay([r]) }] : []),
      ...(isOpen(r) && canEdit
        ? [
            { label: t('sales.send.button'), go: () => start('send', [r]) },
            { label: t('sales.remind.button'), go: () => start('remind', [r]) },
          ]
        : []),
      ...(r.state !== 'void' && canEdit ? [{ label: t('common.edit'), go: () => void navigate({ to: '/b/$businessId/sales/invoices/$invoiceId/edit', params }) }] : []),
      ...(canCreate ? [{ label: t('form.duplicate'), go: () => void navigate({ to: '/b/$businessId/sales/invoices/new', params: { businessId }, search: { copy: r.id } }) }] : []),
    ]
  }
  const openPicked = picked.filter(isOpen)
  const drafted = picked.filter(isDraft)
  const mixed = openPicked.length > 0 && !sameContact(openPicked, (r) => r.contact_id)
  const bulkActions: BulkAction[] = [
    ...(drafted.length && canEdit ? [{ label: t('bulk.post', { n: drafted.length }), go: () => start('post', drafted) }] : []),
    ...(openPicked.length && canEdit
      ? [
          { label: t('bulk.send', { n: openPicked.length }), go: () => start('send', openPicked) },
          { label: t('bulk.remind', { n: openPicked.length }), go: () => start('remind', openPicked) },
        ]
      : []),
    ...(openPicked.length && canCreate ? [{ label: t('bulk.pay', { n: openPicked.length }), go: () => pay(openPicked), disabled: mixed, note: mixed ? t('bulk.oneCustomer') : undefined }] : []),
  ]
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
          <InvoiceTableHeader
            lead={<RowCheck name={t('bulk.selectAll')} checked={picked.length === rows.length} onChange={(v) => tick(rows.map((r) => r.id), v)} />}
            trail={<div className="w-7 shrink-0" />}
            number={t('invoice.number')} customer={t('invoice.customer')} due={t('invoice.due')} status={t('invoice.status')} amount={t('invoice.amount')} />
          {rows.map((r, i) => (
            <HoverRow key={r.id} row={r} selected={ticked.has(r.id)} onTick={(v) => tick([r.id], v)} actions={rowActions(r)} last={i === rows.length - 1} onOpen={() => void navigate({ to: '/b/$businessId/sales/invoices/$invoiceId', params: { businessId, invoiceId: r.id } })} locale={locale} />
          ))}
          <div className="flex justify-between border-t border-border bg-canvas px-5 py-2.5 text-[13px] text-ink-dim">
            <span>{t('sales.list.count', { n: rows.length })}</span>
            <span className="font-mono text-ink">{formatIDR(sumAmounts(rows.map((r) => r.total)))}</span>
          </div>
        </ListShell>
        <SelectionBar count={picked.length} total={formatIDR(sumAmounts(picked.map((r) => r.total)))} actions={bulkActions} onClear={() => setTicked(new Set())} />
        {job && <BulkDialog job={job} invalidate={[salesKeys.all(businessId), ['biz', businessId, 'ledger'], ['biz', businessId, 'email-log']]} onDone={(ids) => tick(ids, false)} onClose={() => setJob(null)} />}
      </PageContent>
    </>
  )
}

/** An invoice row that shows a HoverPreview (Paper) after a short pause. */
function HoverRow({ row: r, last, onOpen, locale, selected, onTick, actions }: { row: Row; selected: boolean; onTick: (v: boolean) => void; actions: RowAction[]; last: boolean; onOpen: () => void; locale: 'id' | 'en' }) {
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
        selected={selected}
        lead={
          <RowControl className="flex h-full items-center" onMouseEnter={leave}>
            <RowCheck name={t('bulk.select', { name: r.number })} checked={selected} onChange={onTick} />
          </RowControl>
        }
        trail={
          <RowControl className="flex h-full w-7 shrink-0 items-center" onMouseEnter={leave}>
            <RowMenu name={r.number} actions={actions} />
          </RowControl>
        }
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
