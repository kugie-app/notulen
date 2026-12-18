import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { formatIDR, sumAmounts, toCents } from '@notulen/ui'
import { ListFooter, SalesListPage } from '../../../../../components/SalesListPage'
import { cleanSearch, DocStatusBadge, listSearch } from '../../../../../components/SalesShared'
import { useDebounced } from '../../../../../components/SalesTotals'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'
import { usePayments } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/payments/')({ validateSearch: listSearch, component: PaymentsPage })

function PaymentsPage() {
  const { businessId } = Route.useParams()
  const s = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const q = useDebounced(s.q ?? '', 250)
  const list = usePayments(businessId, { q, contact_id: s.contact_id, from: s.from, to: s.to })
  return (
    <SalesListPage
      businessId={businessId}
      title={t('sales.payments')}
      newLabel={t('sales.payment.new')}
      newLink={
        can(grants, 'sales', 'create')
          ? (cls, label) => (
              <Link to="/b/$businessId/sales/payments/new" params={{ businessId }} className={cls}>
                {label}
              </Link>
            )
          : undefined
      }
      filters={{ q: s.q ?? '', contact_id: s.contact_id, from: s.from, to: s.to }}
      onFilters={(v) => void navigate({ search: cleanSearch({ ...v }), replace: true })}
      query={list}
      onOpen={(r) => void navigate({ to: '/b/$businessId/sales/payments/$paymentId', params: { businessId, paymentId: r.id } })}
      emptyTitle={t('sales.payment.empty')}
      emptyBody={t('sales.payment.emptyBody')}
      columns={[
        { key: 'n', label: t('sales.col.number'), mono: true, muted: true, render: (r) => r.number },
        { key: 'd', label: t('sales.col.date'), muted: true, render: (r) => formatDate(r.date, locale) },
        { key: 'c', label: t('sales.col.customer'), render: (r) => r.contact_name },
        { key: 'm', label: t('sales.field.method'), muted: true, render: (r) => t(`sales.method.${r.payment_method}`) },
        { key: 'w', label: t('sales.payment.withheld'), align: 'right', mono: true, muted: true, render: (r) => ((toCents(r.withholding) ?? 0n) > 0n ? formatIDR(r.withholding, { symbol: false }) : '–') },
        { key: 's', label: t('sales.col.status'), render: (r) => (r.state === 'void' ? <DocStatusBadge status="void" /> : null) },
        { key: 'a', label: t('sales.payment.received'), align: 'right', mono: true, render: (r) => formatIDR(r.amount) },
      ]}
      footer={(rows) => <ListFooter count={rows.length} total={formatIDR(sumAmounts(rows.filter((r) => r.state !== 'void').map((r) => r.amount)))} />}
    />
  )
}
