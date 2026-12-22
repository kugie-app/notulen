import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { CopySource } from '../../../../../components/CopySource'
import { SalesDocEditor } from '../../../../../components/SalesDocEditor'
import { useOrder } from '../../../../../lib/sales'

const str = (v: unknown) => (typeof v === 'string' && v !== '' ? v : undefined)

export const Route = createFileRoute('/b/$businessId/sales/orders/new')({
  validateSearch: (s: Record<string, unknown>): { contact_id?: string; copy?: string } => ({ contact_id: str(s.contact_id), copy: str(s.copy) }),
  component: NewOrder,
})

function NewOrder() {
  const { businessId } = Route.useParams()
  const s = Route.useSearch()
  const navigate = useNavigate()
  const source = useOrder(businessId, s.copy)
  return (
    <CopySource id={s.copy} query={source}>
      {(doc) => (
        <SalesDocEditor
          key={s.copy ?? s.contact_id ?? ''}
          businessId={businessId}
          kind="order"
          copyFrom={doc}
          contactId={s.contact_id}
          onSaved={(id) => void navigate({ to: '/b/$businessId/sales/orders/$orderId', params: { businessId, orderId: id } })}
        />
      )}
    </CopySource>
  )
}
