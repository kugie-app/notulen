import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { listSearch, PurchaseListPage } from '../../../../../components/purchases/DocList'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/deposits/')({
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
      kind="purchase-deposits"
      title={t('nav.purchases.deposits')}
      statuses={['open', 'applied', 'void']}
      search={Route.useSearch()}
      onSearch={(s) => void navigate({ search: s, replace: true })}
      onOpen={(id) => void navigate({ to: '/b/$businessId/purchases/deposits/$depositId', params: { businessId, depositId: id } })}
      onNew={can(grants, 'purchases', 'create') ? () => void navigate({ to: '/b/$businessId/purchases/deposits/new', params: { businessId } }) : undefined}
      newLabel={t('purchases.deposits.new')}
      empty={t('purchases.deposits.empty')}
      emptyBody={t('purchases.deposits.emptyBody')}
      balanceLabel={t('purchases.col.remaining')}
    />
  )
}
