import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { SalesDocEditor } from '../../../../../components/SalesDocEditor'

export const Route = createFileRoute('/b/$businessId/sales/orders/new')({ component: NewOrder })

function NewOrder() {
  const { businessId } = Route.useParams()
  const navigate = useNavigate()
  return <SalesDocEditor businessId={businessId} kind="order" onSaved={(id) => void navigate({ to: '/b/$businessId/sales/orders/$orderId', params: { businessId, orderId: id } })} />
}
