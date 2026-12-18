import { createFileRoute } from '@tanstack/react-router'
import { ComingSoon } from '../../../../../components/ComingSoon'

export const Route = createFileRoute('/b/$businessId/purchases/orders/')({
  component: () => <ComingSoon title="nav.purchases.orders" />,
})
