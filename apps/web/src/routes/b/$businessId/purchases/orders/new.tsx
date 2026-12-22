import { createFileRoute } from '@tanstack/react-router'
import { CopySource } from '../../../../../components/CopySource'
import { OrderForm } from '../../../../../components/purchases/OrderForm'
import { usePurchaseDoc, type Order } from '../../../../../lib/purchases'

const str = (v: unknown) => (typeof v === 'string' && v !== '' ? v : undefined)

export const Route = createFileRoute('/b/$businessId/purchases/orders/new')({
  validateSearch: (s: Record<string, unknown>): { supplier_id?: string; copy?: string } => ({ supplier_id: str(s.supplier_id), copy: str(s.copy) }),
  component: NewOrder,
})

function NewOrder() {
  const { businessId } = Route.useParams()
  const s = Route.useSearch()
  const source = usePurchaseDoc<Order>(businessId, 'purchase-orders', s.copy)
  return (
    <CopySource id={s.copy} query={source}>
      {(doc) => <OrderForm key={s.copy ?? s.supplier_id ?? ''} businessId={businessId} copyFrom={doc} supplierId={s.supplier_id} />}
    </CopySource>
  )
}
