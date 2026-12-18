import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { formatIDR, sumAmounts } from '@notulen/ui'
import { ListFooter, SalesListPage } from '../../../../../components/SalesListPage'
import { cleanSearch, DocStatusBadge, listSearch } from '../../../../../components/SalesShared'
import { useDebounced } from '../../../../../components/SalesTotals'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'
import { useReturns } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/returns/')({ validateSearch: listSearch, component: ReturnsPage })

function ReturnsPage() {
  const { businessId } = Route.useParams()
  const s = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const q = useDebounced(s.q ?? '', 250)
  const list = useReturns(businessId, { q, contact_id: s.contact_id, from: s.from, to: s.to })
  return (
    <SalesListPage
      businessId={businessId}
      title={t('sales.returns')}
      newLabel={t('sales.return.new')}
      newLink={
        can(grants, 'sales', 'create')
          ? (cls, label) => (
              <Link to="/b/$businessId/sales/returns/new" params={{ businessId }} className={cls}>
                {label}
              </Link>
            )
          : undefined
      }
      filters={{ q: s.q ?? '', contact_id: s.contact_id, from: s.from, to: s.to }}
      onFilters={(v) => void navigate({ search: cleanSearch({ ...v }), replace: true })}
      query={list}
      onOpen={(r) => void navigate({ to: '/b/$businessId/sales/returns/$returnId', params: { businessId, returnId: r.id } })}
      emptyTitle={t('sales.return.empty')}
      emptyBody={t('sales.return.emptyBody')}
      columns={[
        { key: 'n', label: t('sales.col.number'), mono: true, muted: true, render: (r) => r.number },
        { key: 'd', label: t('sales.col.date'), muted: true, render: (r) => formatDate(r.date, locale) },
        { key: 'c', label: t('sales.col.customer'), render: (r) => r.contact_name },
        { key: 'i', label: t('sales.invoice'), mono: true, muted: true, render: (r) => r.invoice_number },
        { key: 's', label: t('sales.col.status'), render: (r) => <DocStatusBadge status={r.state} /> },
        { key: 't', label: t('sales.col.total'), align: 'right', mono: true, render: (r) => formatIDR(r.total) },
      ]}
      footer={(rows) => <ListFooter count={rows.length} total={formatIDR(sumAmounts(rows.filter((r) => r.state !== 'void').map((r) => r.total)))} />}
    />
  )
}
