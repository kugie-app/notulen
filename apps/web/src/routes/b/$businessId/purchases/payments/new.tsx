import { createFileRoute } from '@tanstack/react-router'
import { PaymentForm } from '../../../../../components/purchases/PaymentForm'

const str = (v: unknown) => (typeof v === 'string' && v !== '' ? v : undefined)

export const Route = createFileRoute('/b/$businessId/purchases/payments/new')({
  validateSearch: (s: Record<string, unknown>): { supplier_id?: string; bill_id?: string; bill_ids?: string } => ({ supplier_id: str(s.supplier_id), bill_id: str(s.bill_id), bill_ids: str(s.bill_ids) }),
  component: NewPayment,
})

function NewPayment() {
  const { businessId } = Route.useParams()
  const s = Route.useSearch()
  return <PaymentForm key={`${s.supplier_id ?? ''}-${s.bill_id ?? ''}-${s.bill_ids ?? ''}`} businessId={businessId} supplierId={s.supplier_id} billIds={s.bill_ids ?? s.bill_id} />
}
