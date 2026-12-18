import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { listSearch, PurchaseListPage } from '../../../../../components/purchases/DocList'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/purchases/receipts/')({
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
      kind="goods-receipts"
      title={t('nav.purchases.receipts')}
      statuses={['posted', 'billed', 'void']}
      search={Route.useSearch()}
      onSearch={(s) => void navigate({ search: s, replace: true })}
      onOpen={(id) => void navigate({ to: '/b/$businessId/purchases/receipts/$receiptId', params: { businessId, receiptId: id } })}
      onNew={can(grants, 'purchases', 'create') ? () => void navigate({ to: '/b/$businessId/purchases/receipts/new', params: { businessId } }) : undefined}
      newLabel={t('purchases.receipts.new')}
      empty={t('purchases.receipts.empty')}
      emptyBody={t('purchases.receipts.emptyBody')}
      referenceLabel={t('purchases.col.supplierRef')}
    />
  )
}
