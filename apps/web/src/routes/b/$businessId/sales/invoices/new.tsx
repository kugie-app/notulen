import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { SalesDocEditor } from '../../../../../components/SalesDocEditor'

export const Route = createFileRoute('/b/$businessId/sales/invoices/new')({ component: NewInvoice })

function NewInvoice() {
  const { businessId } = Route.useParams()
  const navigate = useNavigate()
  return (
    <SalesDocEditor
      businessId={businessId}
      kind="invoice"
      onSaved={(id) => void navigate({ to: '/b/$businessId/sales/invoices/$invoiceId', params: { businessId, invoiceId: id } })}
    />
  )
}
