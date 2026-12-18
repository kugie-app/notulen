import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { listSearch, PurchaseListPage } from '../../../../../components/purchases/DocList'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/payments/')({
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
      kind="purchase-payments"
      title={t('nav.purchases.payments')}
      statuses={['posted', 'void']}
      search={Route.useSearch()}
      onSearch={(s) => void navigate({ search: s, replace: true })}
      onOpen={(id) => void navigate({ to: '/b/$businessId/purchases/payments/$paymentId', params: { businessId, paymentId: id } })}
      onNew={can(grants, 'purchases', 'create') ? () => void navigate({ to: '/b/$businessId/purchases/payments/new', params: { businessId } }) : undefined}
      newLabel={t('purchases.payments.new')}
      empty={t('purchases.payments.empty')}
      emptyBody={t('purchases.payments.emptyBody')}
    />
  )
}
