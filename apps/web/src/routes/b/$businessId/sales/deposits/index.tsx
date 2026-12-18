import { useMemo } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { formatIDR, SegmentedControl, sumAmounts } from '@notulen/ui'
import { ListFooter, SalesListPage } from '../../../../../components/SalesListPage'
import { cleanSearch, DocStatusBadge } from '../../../../../components/SalesShared'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'
import { useDeposits } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/deposits/')({
  validateSearch: (s: Record<string, unknown>): { contact_id?: string; open?: boolean; q?: string } => ({
    contact_id: typeof s.contact_id === 'string' && s.contact_id ? s.contact_id : undefined,
    open: s.open === true || s.open === 'true' ? true : undefined,
    q: typeof s.q === 'string' && s.q ? s.q : undefined,
  }),
  component: DepositsPage,
})

/** Uang muka: customer down payments and credits, with what is still unused. */
function DepositsPage() {
  const { businessId } = Route.useParams()
  const s = Route.useSearch()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  const list = useDeposits(businessId, { contact_id: s.contact_id, open: s.open })
  const needle = (s.q ?? '').trim().toLowerCase()
  const data = useMemo(
    () => (list.data ?? []).filter((d) => !needle || d.number.toLowerCase().includes(needle) || d.contact_name.toLowerCase().includes(needle)),
    [list.data, needle],
  )
  return (
    <SalesListPage
      businessId={businessId}
      title={t('sales.deposits')}
      newLabel={t('sales.deposit.new')}
      newLink={
        can(grants, 'sales', 'create')
          ? (cls, label) => (
              <Link to="/b/$businessId/sales/deposits/new" params={{ businessId }} className={cls}>
                {label}
              </Link>
            )
          : undefined
      }
      above={
        <SegmentedControl
          size="sm"
          value={s.open ? 'open' : 'all'}
          onChange={(v) => void navigate({ search: (p) => cleanSearch({ ...p, open: v === 'open' ? true : undefined }), replace: true })}
          options={[
            { value: 'all', label: t('sales.deposit.all') },
            { value: 'open', label: t('sales.deposit.unused') },
          ]}
        />
      }
      filters={{ q: s.q ?? '', contact_id: s.contact_id }}
      onFilters={(v) => void navigate({ search: (p) => cleanSearch({ ...p, q: v.q, contact_id: v.contact_id }), replace: true })}
      query={{ ...list, data }}
      onOpen={(r) => void navigate({ to: '/b/$businessId/sales/deposits/$depositId', params: { businessId, depositId: r.id } })}
      emptyTitle={t('sales.deposit.empty')}
      emptyBody={t('sales.deposit.emptyBody')}
      columns={[
        { key: 'n', label: t('sales.col.number'), mono: true, muted: true, render: (r) => r.number },
        { key: 'd', label: t('sales.col.date'), muted: true, render: (r) => formatDate(r.date, locale) },
        { key: 'c', label: t('sales.col.customer'), render: (r) => r.contact_name },
        { key: 's', label: t('sales.col.status'), render: (r) => (r.state === 'void' ? <DocStatusBadge status="void" /> : r.return_id ? t('sales.deposit.fromReturn') : r.payment_id ? t('sales.deposit.fromPayment') : null) },
        { key: 'a', label: t('sales.col.amount'), align: 'right', mono: true, muted: true, render: (r) => formatIDR(r.amount, { symbol: false }) },
        { key: 'b', label: t('sales.deposit.balance'), align: 'right', mono: true, render: (r) => formatIDR(r.balance) },
      ]}
      footer={(rows) => <ListFooter count={rows.length} total={formatIDR(sumAmounts(rows.filter((r) => r.state !== 'void').map((r) => r.balance)))} />}
    />
  )
}
