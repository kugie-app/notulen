import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { SalesDocEditor } from '../../../../../components/SalesDocEditor'

export const Route = createFileRoute('/b/$businessId/sales/quotes/new')({ component: NewQuote })

function NewQuote() {
  const { businessId } = Route.useParams()
  const navigate = useNavigate()
  return <SalesDocEditor businessId={businessId} kind="quote" onSaved={(id) => void navigate({ to: '/b/$businessId/sales/quotes/$quoteId', params: { businessId, quoteId: id } })} />
}
