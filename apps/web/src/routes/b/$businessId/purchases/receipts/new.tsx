import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { EmptyState, PageContent, PageSpinner, TopBar } from '@notulen/ui'
import { ReceiptForm } from '../../../../../components/purchases/ReceiptForm'
import { usePurchaseDoc, type Order } from '../../../../../lib/purchases'

export const Route = createFileRoute('/b/$businessId/purchases/receipts/new')({
  validateSearch: (s: Record<string, unknown>): { order_id?: string } => ({ order_id: typeof s.order_id === 'string' && s.order_id ? s.order_id : undefined }),
  component: NewReceipt,
})

function NewReceipt() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { order_id } = Route.useSearch()
  const order = usePurchaseDoc<Order>(businessId, 'purchase-orders', order_id)
  if (order_id && !order.data) {
    return (
      <>
        <TopBar title={t('purchases.receipts.new')} />
        <PageContent>{order.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  return <ReceiptForm key={order_id ?? 'direct'} businessId={businessId} order={order.data} />
}
