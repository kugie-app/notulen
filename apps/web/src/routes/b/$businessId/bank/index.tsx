import { createFileRoute } from '@tanstack/react-router'
import { ComingSoon } from '../../../../components/ComingSoon'

export const Route = createFileRoute('/b/$businessId/bank/')({
  component: () => <ComingSoon title="nav.bank" />,
})
