import { createFileRoute } from '@tanstack/react-router'
import { OrderForm } from '../../../../../components/purchases/OrderForm'

export const Route = createFileRoute('/b/$businessId/purchases/orders/new')({ component: NewOrder })

function NewOrder() {
  const { businessId } = Route.useParams()
  return <OrderForm businessId={businessId} />
}
