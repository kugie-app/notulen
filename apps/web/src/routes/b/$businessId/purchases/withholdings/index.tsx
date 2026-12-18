import { createFileRoute } from '@tanstack/react-router'
import { ComingSoon } from '../../../../../components/ComingSoon'

export const Route = createFileRoute('/b/$businessId/purchases/withholdings/')({
  component: () => <ComingSoon title="nav.purchases.withholdings" />,
})
