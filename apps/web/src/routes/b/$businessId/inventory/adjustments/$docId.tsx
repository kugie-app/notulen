import { createFileRoute } from '@tanstack/react-router'
import { StockDocPage } from '../../../../../components/InventoryDocs'

export const Route = createFileRoute('/b/$businessId/inventory/adjustments/$docId')({ component: Doc })

function Doc() {
  const { businessId, docId } = Route.useParams()
  return <StockDocPage key={docId} businessId={businessId} kind="stock-adjustments" docId={docId} />
}
