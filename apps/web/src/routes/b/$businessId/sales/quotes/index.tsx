import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { formatIDR, sumAmounts } from '@notulen/ui'
import { ListFooter, SalesListPage } from '../../../../../components/SalesListPage'
import { cleanSearch, DocStatusBadge, listSearch } from '../../../../../components/SalesShared'
import { useDebounced } from '../../../../../components/SalesTotals'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'
import { useQuotes } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/quotes/')({ validateSearch: listSearch, component: QuotesPage })

function QuotesPage() {
  const { businessId } = Route.useParams()
  const s = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const q = useDebounced(s.q ?? '', 250)
  const list = useQuotes(businessId, { q, contact_id: s.contact_id, from: s.from, to: s.to })
  return (
    <SalesListPage
      businessId={businessId}
      title={t('sales.quotes')}
      newLabel={t('sales.quote.new')}
      newLink={
        can(grants, 'sales', 'create')
          ? (cls, label) => (
              <Link to="/b/$businessId/sales/quotes/new" params={{ businessId }} className={cls}>
                {label}
              </Link>
            )
          : undefined
      }
      filters={{ q: s.q ?? '', contact_id: s.contact_id, from: s.from, to: s.to }}
      onFilters={(v) => void navigate({ search: cleanSearch({ ...v }), replace: true })}
      query={list}
      onOpen={(r) => void navigate({ to: '/b/$businessId/sales/quotes/$quoteId', params: { businessId, quoteId: r.id } })}
      emptyTitle={t('sales.quote.empty')}
      emptyBody={t('sales.quote.emptyBody')}
      columns={[
        { key: 'n', label: t('sales.col.number'), mono: true, muted: true, render: (r) => r.number },
        { key: 'd', label: t('sales.col.date'), muted: true, render: (r) => formatDate(r.date, locale) },
        { key: 'c', label: t('sales.col.customer'), render: (r) => r.contact_name },
        { key: 'r', label: t('sales.col.reference'), muted: true, render: (r) => r.reference },
        { key: 's', label: t('sales.col.status'), render: (r) => <DocStatusBadge status={r.status} /> },
        { key: 't', label: t('sales.col.total'), align: 'right', mono: true, render: (r) => formatIDR(r.total) },
      ]}
      footer={(rows) => <ListFooter count={rows.length} total={formatIDR(sumAmounts(rows.map((r) => r.total)))} />}
    />
  )
}
