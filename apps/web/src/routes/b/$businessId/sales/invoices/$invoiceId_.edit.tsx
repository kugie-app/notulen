import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { EmptyState, PageSpinner } from '@notulen/ui'
import { SalesDocEditor } from '../../../../../components/SalesDocEditor'
import { errorMessage } from '../../../../../lib/errors'
import { useInvoice } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/invoices/$invoiceId_/edit')({ component: EditInvoice })

function EditInvoice() {
  const { businessId, invoiceId } = Route.useParams()
  const t = useT()
  const navigate = useNavigate()
  const q = useInvoice(businessId, invoiceId)
  if (q.isPending) return <PageSpinner />
  if (q.error || !q.data) return <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
  if (q.data.state === 'void') return <EmptyState title={t('sales.invoice.voidNoEdit')} />
  return (
    <SalesDocEditor
      key={q.data.id}
      businessId={businessId}
      kind="invoice"
      doc={q.data}
      onSaved={(id) => void navigate({ to: '/b/$businessId/sales/invoices/$invoiceId', params: { businessId, invoiceId: id } })}
    />
  )
}
