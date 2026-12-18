import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { EmptyState, PageSpinner } from '@notulen/ui'
import { SalesDocEditor } from '../../../../../components/SalesDocEditor'
import { errorMessage } from '../../../../../lib/errors'
import { useQuote } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/quotes/$quoteId_/edit')({ component: EditQuote })

function EditQuote() {
  const { businessId, quoteId } = Route.useParams()
  const t = useT()
  const navigate = useNavigate()
  const q = useQuote(businessId, quoteId)
  if (q.isPending) return <PageSpinner />
  if (q.error || !q.data) return <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
  return (
    <SalesDocEditor
      key={q.data.id}
      businessId={businessId}
      kind="quote"
      doc={q.data}
      onSaved={(id) => void navigate({ to: '/b/$businessId/sales/quotes/$quoteId', params: { businessId, quoteId: id } })}
    />
  )
}
