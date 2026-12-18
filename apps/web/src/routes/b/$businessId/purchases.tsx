import { createFileRoute } from '@tanstack/react-router'
import { ComingSoon } from '../../../components/ComingSoon'

// Placeholder: the module owner replaces this component with the real screen.
export const Route = createFileRoute('/b/$businessId/purchases')({
  component: () => <ComingSoon title="nav.purchases" />,
})
