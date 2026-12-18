import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { listSearch, PurchaseListPage } from '../../../../../components/purchases/DocList'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/exchanges/')({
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
      kind="invoice-exchanges"
      title={t('nav.purchases.exchanges')}
      statuses={['open', 'scheduled', 'paid', 'cancelled']}
      search={Route.useSearch()}
      onSearch={(s) => void navigate({ search: s, replace: true })}
      onOpen={(id) => void navigate({ to: '/b/$businessId/purchases/exchanges/$exchangeId', params: { businessId, exchangeId: id } })}
      onNew={can(grants, 'purchases', 'create') ? () => void navigate({ to: '/b/$businessId/purchases/exchanges/new', params: { businessId } }) : undefined}
      newLabel={t('purchases.exchanges.new')}
      empty={t('purchases.exchanges.empty')}
      emptyBody={t('purchases.exchanges.emptyBody')}
    />
  )
}
