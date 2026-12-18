import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { formatDate, useLocale, useT, type MessageKey } from '@notulen/i18n'
import { Amount, Button, Combobox, DateRangePicker, EmptyState, PageContent, PageSpinner, SearchField, Table, TBody, TD, TH, THead, TR, Tabs, TopBar } from '@notulen/ui'
import { useContactOptions } from '../../lib/contacts'
import { isOverdue, usePurchaseList, type DocRow, type PurchaseKind } from '../../lib/purchases'
import { today, withMonthDefault } from '../../lib/dates'
import { StatusBadge, useDebounced } from './common'

const ISO = /^\d{4}-\d{2}-\d{2}$/

export interface ListSearch {
  from?: string
  to?: string
  q?: string
  supplier?: string
  status?: string
}

/** validateSearch for purchase lists: ?from=&to=&q=&supplier=&status= */
export function listSearch(s: Record<string, unknown>): ListSearch {
  const str = (v: unknown) => (typeof v === 'string' && v !== '' ? v : undefined)
  return {
    from: typeof s.from === 'string' && ISO.test(s.from) ? s.from : undefined,
    to: typeof s.to === 'string' && ISO.test(s.to) ? s.to : undefined,
    q: str(s.q),
    supplier: str(s.supplier),
    status: str(s.status),
  }
}

/** Search box and supplier filter above a list. */
export function ListToolbar({
  businessId,
  q,
  supplier,
  onChange,
  placeholder,
  children,
}: {
  businessId: string
  q: string
  supplier: string
  onChange: (patch: { q?: string; supplier?: string }) => void
  placeholder?: string
  children?: ReactNode
}) {
  const t = useT()
  const sup = useContactOptions(businessId, 'supplier')
  const [text, setText] = useState(q)
  const typed = useDebounced(text, 300)
  const last = useRef(q)
  useEffect(() => {
    if (typed === last.current) return
    last.current = typed
    onChange({ q: typed })
  }, [typed, onChange])
  return (
    <div className="flex flex-wrap items-center gap-3">
      <SearchField size="sm" shortcut="" className="w-[300px]" placeholder={placeholder ?? t('purchases.list.search')} value={text} onChange={(e) => setText(e.target.value)} aria-label={t('purchases.list.search')} />
      <div className="flex-1" />
      <Combobox className="w-[220px]" value={supplier || null} onChange={(v) => onChange({ supplier: v ?? '' })} options={sup.options} placeholder={t('purchases.list.allSuppliers')} />
      {children}
    </div>
  )
}

/** Status tabs with counts. */
export function StatusTabs({ statuses, rows, value, onChange }: { statuses: string[]; rows: DocRow[]; value: string; onChange: (v: string) => void }) {
  const t = useT()
  const counts = useMemo(() => {
    const m = new Map<string, number>()
    for (const r of rows) m.set(r.status, (m.get(r.status) ?? 0) + 1)
    return m
  }, [rows])
  return (
    <Tabs
      value={value || 'all'}
      onChange={(v) => onChange(v === 'all' ? '' : v)}
      options={[{ value: 'all', label: t('purchases.tab.all'), count: rows.length }, ...statuses.map((s) => ({ value: s, label: t(`purchases.status.${s}` as MessageKey), count: counts.get(s) ?? 0 }))]}
    />
  )
}

/** Table of purchase documents: number, date, supplier, reference, status, total (and balance). */
export function DocTable({
  rows,
  isPending,
  error,
  onOpen,
  empty,
  emptyBody,
  showDue,
  balanceLabel,
  referenceLabel,
  dueLabel,
}: {
  rows: DocRow[]
  isPending: boolean
  error: unknown
  onOpen: (id: string) => void
  empty: string
  emptyBody?: ReactNode
  showDue?: boolean
  balanceLabel?: string
  referenceLabel?: string
  dueLabel?: string
}) {
  const t = useT()
  const { locale } = useLocale()
  const now = today()
  return (
    <div className="overflow-hidden rounded-[10px] border border-border">
      {isPending ? (
        <PageSpinner />
      ) : error ? (
        <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
      ) : rows.length === 0 ? (
        <EmptyState title={empty} description={emptyBody} />
      ) : (
        <Table>
          <THead>
            <tr>
              <TH className="w-36">{t('purchases.col.number')}</TH>
              <TH className="w-28">{t('purchases.col.date')}</TH>
              <TH>{t('purchases.col.supplier')}</TH>
              <TH className="max-[1180px]:hidden">{referenceLabel ?? t('purchases.col.reference')}</TH>
              {showDue && <TH className="w-28">{dueLabel ?? t('purchases.col.due')}</TH>}
              <TH className="w-32">{t('purchases.col.status')}</TH>
              <TH align="right" className="w-36">
                {t('purchases.col.total')}
              </TH>
              {balanceLabel && (
                <TH align="right" className="w-36">
                  {balanceLabel}
                </TH>
              )}
            </tr>
          </THead>
          <TBody>
            {rows.map((r) => {
              const late = showDue && isOverdue(r, now)
              return (
                <TR key={r.id} onClick={() => onOpen(r.id)}>
                  <TD mono muted>
                    {r.number}
                  </TD>
                  <TD muted className="text-[13px]">
                    {formatDate(r.date, locale)}
                  </TD>
                  <TD>
                    <span className="block max-w-[260px] truncate">{r.supplier_name}</span>
                  </TD>
                  <TD muted className="text-[13px] max-[1180px]:hidden">
                    <span className="block max-w-[220px] truncate">{r.reference || '–'}</span>
                  </TD>
                  {showDue && (
                    <TD className={late ? 'text-[13px] text-negative' : 'text-[13px] text-ink-dim'}>
                      {r.due_date ? formatDate(r.due_date, locale) : '–'}
                    </TD>
                  )}
                  <TD>
                    <StatusBadge status={r.status} overdue={late} />
                  </TD>
                  <TD align="right" mono>
                    <Amount value={r.total} symbol={false} />
                  </TD>
                  {balanceLabel && (
                    <TD align="right" mono>
                      <Amount value={r.balance ?? '0'} symbol={false} />
                    </TD>
                  )}
                </TR>
              )
            })}
          </TBody>
        </Table>
      )}
    </div>
  )
}

/** A whole list screen: top bar with "new", status tabs, search, supplier and period filters, table. */
export function PurchaseListPage({
  businessId,
  kind,
  title,
  statuses,
  search,
  onSearch,
  onOpen,
  onNew,
  newLabel,
  empty,
  emptyBody,
  showDue,
  balanceLabel,
  referenceLabel,
  dueLabel,
  actions,
}: {
  businessId: string
  kind: PurchaseKind
  title: string
  statuses: string[]
  search: ListSearch
  onSearch: (s: ListSearch) => void
  onOpen: (id: string) => void
  onNew?: () => void
  newLabel?: string
  empty: string
  emptyBody?: ReactNode
  showDue?: boolean
  balanceLabel?: string
  referenceLabel?: string
  dueLabel?: string
  actions?: ReactNode
}) {
  const { from, to } = withMonthDefault(search)
  const list = usePurchaseList(businessId, kind, { from, to, supplier_id: search.supplier, q: search.q })
  const all = list.data ?? []
  const rows = search.status ? all.filter((r) => r.status === search.status) : all
  const go = (patch: Partial<ListSearch>) => onSearch({ ...search, ...patch })
  return (
    <>
      <TopBar
        title={title}
        actions={
          <>
            {actions}
            {onNew && <Button size="sm" label={newLabel} onClick={onNew} />}
          </>
        }
      />
      <PageContent>
        <StatusTabs statuses={statuses} rows={all} value={search.status ?? ''} onChange={(v) => go({ status: v || undefined })} />
        <ListToolbar
          businessId={businessId}
          q={search.q ?? ''}
          supplier={search.supplier ?? ''}
          onChange={(p) => go({ ...(p.q !== undefined ? { q: p.q || undefined } : {}), ...(p.supplier !== undefined ? { supplier: p.supplier || undefined } : {}) })}
        >
          <DateRangePicker value={{ from, to }} onChange={(r) => go(r)} />
        </ListToolbar>
        <DocTable rows={rows} isPending={list.isPending} error={list.error} onOpen={onOpen} empty={empty} emptyBody={emptyBody} showDue={showDue} balanceLabel={balanceLabel} referenceLabel={referenceLabel} dueLabel={dueLabel} />
      </PageContent>
    </>
  )
}
