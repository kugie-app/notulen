import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { EmptyState, PageSpinner } from '@notulen/ui'
import { SalesDocEditor } from '../../../../../components/SalesDocEditor'
import { errorMessage } from '../../../../../lib/errors'
import { useOrder } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/orders/$orderId_/edit')({ component: EditOrder })

function EditOrder() {
  const { businessId, orderId } = Route.useParams()
  const t = useT()
  const navigate = useNavigate()
  const q = useOrder(businessId, orderId)
  if (q.isPending) return <PageSpinner />
  if (q.error || !q.data) return <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
  return (
    <SalesDocEditor
      key={q.data.id}
      businessId={businessId}
      kind="order"
      doc={q.data}
      onSaved={(id) => void navigate({ to: '/b/$businessId/sales/orders/$orderId', params: { businessId, orderId: id } })}
    />
  )
}
