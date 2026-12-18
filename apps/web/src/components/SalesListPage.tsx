import type { ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { buttonClasses, PageContent, Table, TBody, TD, TH, THead, TopBar, TR } from '@notulen/ui'
import { ListShell, SalesListFilters, type ListFilterValue } from './SalesShared'

export interface Column<R> {
  key: string
  label: ReactNode
  align?: 'left' | 'right'
  mono?: boolean
  muted?: boolean
  render: (r: R) => ReactNode
}

/**
 * The common shape of the sales lists other than invoices: a title with a
 * "new" button, filters, and a table of rows that open the document.
 */
export function SalesListPage<R extends { id: string }>({
  businessId,
  title,
  newLabel,
  newLink,
  filters,
  onFilters,
  query,
  columns,
  onOpen,
  emptyTitle,
  emptyBody,
  footer,
  above,
  hideContactFilter,
}: {
  businessId: string
  title: string
  newLabel?: string
  /** A rendered Link to the "new" screen; omitted without the create grant */
  newLink?: (className: string, label: string) => ReactNode
  filters: ListFilterValue
  onFilters: (v: ListFilterValue) => void
  query: { data?: R[]; isPending: boolean; error: unknown }
  columns: Column<R>[]
  onOpen: (r: R) => void
  emptyTitle: string
  emptyBody?: string
  footer?: (rows: R[]) => ReactNode
  above?: ReactNode
  hideContactFilter?: boolean
}) {
  const t = useT()
  const rows = query.data ?? []
  const filtered = Boolean(filters.q || filters.contact_id || filters.from)
  const create = newLink && newLabel ? newLink(buttonClasses({ size: 'sm' }), newLabel) : null
  return (
    <>
      <TopBar title={title} actions={create} />
      <PageContent>
        {above}
        {!hideContactFilter && <SalesListFilters businessId={businessId} value={filters} onChange={onFilters} />}
        <ListShell
          pending={query.isPending}
          error={query.error}
          empty={rows.length === 0}
          emptyTitle={filtered ? t('sales.emptyFiltered') : emptyTitle}
          emptyBody={filtered ? undefined : emptyBody}
          action={filtered ? undefined : create}
        >
          <Table>
            <THead>
              <TR>
                {columns.map((c) => (
                  <TH key={c.key} align={c.align}>
                    {c.label}
                  </TH>
                ))}
              </TR>
            </THead>
            <TBody>
              {rows.map((r) => (
                <TR key={r.id} onClick={() => onOpen(r)} className="cursor-pointer">
                  {columns.map((c) => (
                    <TD key={c.key} align={c.align} mono={c.mono} muted={c.muted}>
                      {c.render(r)}
                    </TD>
                  ))}
                </TR>
              ))}
            </TBody>
          </Table>
          {footer?.(rows)}
        </ListShell>
      </PageContent>
    </>
  )
}

export function ListFooter({ count, total }: { count: number; total?: ReactNode }) {
  const t = useT()
  return (
    <div className="flex justify-between border-t border-border bg-canvas px-5 py-2.5 text-[13px] text-ink-dim">
      <span>{t('sales.list.count', { n: count })}</span>
      {total !== undefined && <span className="font-mono text-ink">{total}</span>}
    </div>
  )
}

