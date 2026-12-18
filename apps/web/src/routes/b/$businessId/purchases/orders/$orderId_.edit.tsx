import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { EmptyState, PageContent, PageSpinner, TopBar } from '@notulen/ui'
import { OrderForm } from '../../../../../components/purchases/OrderForm'
import { usePurchaseDoc, type Order } from '../../../../../lib/purchases'

export const Route = createFileRoute('/b/$businessId/purchases/orders/$orderId_/edit')({ component: EditOrder })

function EditOrder() {
  const { businessId, orderId } = Route.useParams()
  const t = useT()
  const q = usePurchaseDoc<Order>(businessId, 'purchase-orders', orderId)
  if (!q.data) {
    return (
      <>
        <TopBar title={t('nav.purchases.orders')} />
        <PageContent>{q.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  return <OrderForm key={q.data.id} businessId={businessId} order={q.data} />
}
