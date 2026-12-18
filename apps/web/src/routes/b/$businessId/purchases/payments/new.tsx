import { createFileRoute } from '@tanstack/react-router'
import { PaymentForm } from '../../../../../components/purchases/PaymentForm'

const str = (v: unknown) => (typeof v === 'string' && v !== '' ? v : undefined)

export const Route = createFileRoute('/b/$businessId/purchases/payments/new')({
  validateSearch: (s: Record<string, unknown>): { supplier_id?: string; bill_id?: string } => ({ supplier_id: str(s.supplier_id), bill_id: str(s.bill_id) }),
  component: NewPayment,
})

function NewPayment() {
  const { businessId } = Route.useParams()
  const s = Route.useSearch()
  return <PaymentForm key={`${s.supplier_id ?? ''}-${s.bill_id ?? ''}`} businessId={businessId} supplierId={s.supplier_id} billId={s.bill_id} />
}
