import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { CopySource } from '../../../../../components/CopySource'
import { SalesDocEditor } from '../../../../../components/SalesDocEditor'
import { useInvoice } from '../../../../../lib/sales'

const str = (v: unknown) => (typeof v === 'string' && v !== '' ? v : undefined)

export const Route = createFileRoute('/b/$businessId/sales/invoices/new')({
  validateSearch: (s: Record<string, unknown>): { contact_id?: string; copy?: string } => ({ contact_id: str(s.contact_id), copy: str(s.copy) }),
  component: NewInvoice,
})

function NewInvoice() {
  const { businessId } = Route.useParams()
  const s = Route.useSearch()
  const navigate = useNavigate()
  const source = useInvoice(businessId, s.copy)
  return (
    <CopySource id={s.copy} query={source}>
      {(doc) => (
        <SalesDocEditor
          key={s.copy ?? s.contact_id ?? ''}
          businessId={businessId}
          kind="invoice"
          copyFrom={doc}
          contactId={s.contact_id}
          onSaved={(id) => void navigate({ to: '/b/$businessId/sales/invoices/$invoiceId', params: { businessId, invoiceId: id } })}
        />
      )}
    </CopySource>
  )
}
