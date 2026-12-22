import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Button, DateRangePicker, EmptyState, InvoiceRow, InvoiceTableHeader, PageContent, PageSpinner, sumAmounts, Tabs, TopBar, toCents } from '@notulen/ui'
import { ListToolbar, listSearch, type ListSearch } from '../../../../../components/purchases/DocList'
import { RowCheck, RowControl, RowMenu, SelectionBar, type RowAction } from '../../../../../components/RowMenu'
import { StatusBadge } from '../../../../../components/purchases/common'
import { sameContact } from '../../../../../lib/bulk'
import { monthRange, today, withMonthDefault } from '../../../../../lib/dates'
import { can } from '../../../../../lib/grants'
import { billStats, BILL_TABS, creditablePpn, isOverdue, isUnpaid, matchesBillTab, usePurchaseList, type BillTab, type DocRow } from '../../../../../lib/purchases'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/bills/')({
  // ?overdue=true (the payables_overdue action) opens the overdue tab.
  validateSearch: (s: Record<string, unknown>): ListSearch & { overdue?: boolean } => ({
    ...listSearch(s),
    overdue: s.overdue === true || s.overdue === 'true' || s.overdue === '1' ? true : undefined,
  }),
  component: BillsPage,
})

/** PPN masukan of this month's bills, from the list rows. */
function usePpnThisMonth(businessId: string) {
  const m = monthRange()
  const list = usePurchaseList(businessId, 'purchase-bills', { from: m.from, to: m.to })
  return { value: creditablePpn(list.data ?? []), ready: list.isSuccess }
}

function BillsPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const s = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const { from, to } = withMonthDefault(s)
  const tab: BillTab = s.overdue ? 'overdue' : (BILL_TABS as string[]).includes(s.status ?? '') ? (s.status as BillTab) : 'all'
  const now = today()

  // Unpaid bills are shown whatever their date; the other tabs follow the period.
  const unpaid = usePurchaseList(businessId, 'purchase-bills', { unpaid: true, supplier_id: s.supplier, q: s.q })
  const dated = usePurchaseList(businessId, 'purchase-bills', { from, to, supplier_id: s.supplier, q: s.q })
  const unpaidRows = useMemo(() => unpaid.data ?? [], [unpaid.data])
  const datedRows = useMemo(() => dated.data ?? [], [dated.data])
  const stats = billStats(unpaidRows, now)
  const ppn = usePpnThisMonth(businessId)

  const source = tab === 'unpaid' || tab === 'overdue' ? unpaid : dated
  const rows: DocRow[] = (source.data ?? []).filter((r) => matchesBillTab(r, tab, now))
  const counts: Record<BillTab, number> = {
    all: datedRows.length,
    unpaid: unpaidRows.filter((r) => isUnpaid(r.status)).length,
    overdue: unpaidRows.filter((r) => isOverdue(r, now)).length,
    paid: datedRows.filter((r) => r.status === 'paid').length,
    void: datedRows.filter((r) => r.status === 'void').length,
  }
  const canCreate = can(grants, 'purchases', 'create')
  const canEdit = can(grants, 'purchases', 'edit')
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set())
  const picked = rows.filter((r) => ticked.has(r.id))
  const tick = (ids: string[], on: boolean) =>
    setTicked((x) => {
      const next = new Set(x)
      for (const id of ids) if (on) next.add(id)
      else next.delete(id)
      return next
    })
  const pay = (list: DocRow[]) => void navigate({ to: '/b/$businessId/purchases/payments/new', params: { businessId }, search: { supplier_id: list[0]?.supplier_id, bill_ids: list.map((r) => r.id).join(',') } })
  const rowActions = (r: DocRow): RowAction[] => [
    ...(isUnpaid(r.status) && canCreate ? [{ label: t('purchases.pay.title'), go: () => pay([r]) }] : []),
    ...(r.status !== 'void' && canEdit ? [{ label: t('common.edit'), go: () => void navigate({ to: '/b/$businessId/purchases/bills/$billId/edit', params: { businessId, billId: r.id } }) }] : []),
    ...(canCreate ? [{ label: t('form.duplicate'), go: () => void navigate({ to: '/b/$businessId/purchases/bills/new', params: { businessId }, search: { copy: r.id } }) }] : []),
    ...(r.status !== 'void' && canCreate ? [{ label: t('purchases.bill.return'), go: () => void navigate({ to: '/b/$businessId/purchases/returns/new', params: { businessId }, search: { bill_id: r.id } }) }] : []),
  ]
  const payable = picked.filter((r) => isUnpaid(r.status))
  const mixed = payable.length > 0 && !sameContact(payable, (r) => r.supplier_id)
  const amountOf = (r: DocRow) => (isUnpaid(r.status) ? (r.balance ?? r.total) : r.total)
  // "B" opens a new bill, like the shortcut on the button says.
  useEffect(() => {
    if (!canCreate) return
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null
      if (e.key.toLowerCase() !== 'b' || e.metaKey || e.ctrlKey || e.altKey || (el && (el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName)))) return
      e.preventDefault()
      void navigate({ to: '/b/$businessId/purchases/bills/new', params: { businessId } })
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [canCreate, navigate, businessId])
  const go = (patch: Partial<typeof s>) => void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: true })

  return (
    <>
      <TopBar
        title={t('nav.purchases.bills')}
        actions={
          canCreate ? (
            <Button size="sm" label={t('purchases.bill.record')} shortcut="B" onClick={() => void navigate({ to: '/b/$businessId/purchases/bills/new', params: { businessId } })} />
          ) : undefined
        }
      />
      <PageContent>
        <div className="flex flex-wrap gap-[40px]">
          <Stat label={t('purchases.stat.unpaid')} value={<Amount value={stats.unpaid} />} />
          <Stat label={t('purchases.stat.dueWeek')} value={<Amount value={stats.dueWeek} />} tone={toCents(stats.dueWeek) ? 'warning' : undefined} />
          <Stat
            label={t('purchases.stat.ppnMonth', { month: formatDate(now, locale, 'monthYear') })}
            value={ppn.ready ? <Amount value={ppn.value} /> : '…'}
          />
        </div>
        <Tabs value={tab} onChange={(v) => go({ status: v === 'all' || v === 'overdue' ? undefined : v, overdue: v === 'overdue' ? true : undefined })} options={BILL_TABS.map((v) => ({ value: v, label: t(`purchases.billTab.${v}`), count: counts[v] }))} />
        <ListToolbar businessId={businessId} q={s.q ?? ''} supplier={s.supplier ?? ''} placeholder={t('purchases.bill.search')} onChange={(p) => go({ q: p.q !== undefined ? p.q || undefined : s.q, supplier: p.supplier !== undefined ? p.supplier || undefined : s.supplier })}>
          {tab !== 'unpaid' && tab !== 'overdue' && <DateRangePicker value={{ from, to }} onChange={(r) => go(r)} />}
        </ListToolbar>
        <div className="overflow-hidden rounded-[10px] border border-border">
          {source.isPending ? (
            <PageSpinner />
          ) : source.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState title={t('purchases.bill.empty')} description={t('purchases.bill.emptyBody')} />
          ) : (
            <div className="[&>div:first-child]:border-t-0">
              <InvoiceTableHeader
                lead={canCreate && <RowCheck name={t('bulk.selectAll')} checked={picked.length === rows.length} onChange={(v) => tick(rows.map((r) => r.id), v)} />}
                trail={<div className="w-7 shrink-0" />}
                number={t('purchases.col.number')} customer={t('purchases.col.supplier')} due={t('purchases.col.due')} status={t('purchases.col.status')} amount={t('purchases.col.balance')} />
              {rows.map((r, i) => {
                const late = isOverdue(r, now)
                return (
                  <InvoiceRow
                    key={r.id}
                    selected={ticked.has(r.id)}
                    lead={
                      canCreate && (
                        <RowControl className="flex h-full items-center">
                          <RowCheck name={t('bulk.select', { name: r.number })} checked={ticked.has(r.id)} onChange={(v) => tick([r.id], v)} />
                        </RowControl>
                      )
                    }
                    trail={
                      <RowControl className="flex h-full w-7 shrink-0 items-center">
                        <RowMenu name={r.number} actions={rowActions(r)} />
                      </RowControl>
                    }
                    number={r.number}
                    customer={
                      <span className="flex items-baseline gap-2">
                        <span className="truncate">{r.supplier_name}</span>
                        {r.reference && <span className="truncate font-mono text-[12px] text-ink-faint">{r.reference}</span>}
                      </span>
                    }
                    due={r.due_date ? formatDate(r.due_date, locale, 'short') : '–'}
                    overdue={late}
                    status={<StatusBadge status={r.status} overdue={late} />}
                    amount={<Amount value={amountOf(r)} symbol={false} />}
                    last={i === rows.length - 1}
                    onClick={() => void navigate({ to: '/b/$businessId/purchases/bills/$billId', params: { businessId, billId: r.id } })}
                  />
                )
              })}
            </div>
          )}
        </div>
        <SelectionBar
          count={picked.length}
          total={<Amount value={sumAmounts(picked.map(amountOf))} />}
          actions={payable.length && canCreate ? [{ label: t('bulk.pay', { n: payable.length }), go: () => pay(payable), disabled: mixed, note: mixed ? t('bulk.oneSupplier') : undefined }] : []}
          onClear={() => setTicked(new Set())}
        />
      </PageContent>
    </>
  )
}

function Stat({ label, value, tone, hint }: { label: string; value: ReactNode; tone?: 'warning'; hint?: string }) {
  return (
    <div className="flex flex-col gap-1">
      <p className="text-[13px] text-ink-dim">{label}</p>
      <p className={`text-[22px] leading-[28px] font-medium tracking-[-0.02em] ${tone === 'warning' ? 'text-warning' : 'text-ink'}`}>{value}</p>
      {hint && <p className="text-[11px] text-ink-faint">{hint}</p>}
    </div>
  )
}
