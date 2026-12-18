import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { listSearch, PurchaseListPage } from '../../../../../components/purchases/DocList'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/orders/')({
  validateSearch: listSearch,
  component: ListPage,
})

function ListPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  return (
    <PurchaseListPage
      businessId={businessId}
      kind="purchase-orders"
      title={t('nav.purchases.orders')}
      statuses={['open', 'partial', 'received', 'closed', 'void']}
      search={Route.useSearch()}
      onSearch={(s) => void navigate({ search: s, replace: true })}
      onOpen={(id) => void navigate({ to: '/b/$businessId/purchases/orders/$orderId', params: { businessId, orderId: id } })}
      onNew={can(grants, 'purchases', 'create') ? () => void navigate({ to: '/b/$businessId/purchases/orders/new', params: { businessId } }) : undefined}
      newLabel={t('purchases.orders.new')}
      empty={t('purchases.orders.empty')}
      emptyBody={t('purchases.orders.emptyBody')}
      showDue
      dueLabel={t('purchases.col.expected')}
      referenceLabel={t('purchases.col.supplierRef')}
    />
  )
}
