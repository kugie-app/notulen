import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { EmptyState, PageSpinner } from '@notulen/ui'
import { ExpenseEditor } from '../../../../components/expenses/ExpenseEditor'
import { useExpense } from '../../../../lib/expenses'

export const Route = createFileRoute('/b/$businessId/expenses/$expenseId_/edit')({ component: EditExpense })

function EditExpense() {
  const { businessId, expenseId } = Route.useParams()
  const t = useT()
  const e = useExpense(businessId, expenseId)
  if (e.isPending) return <PageSpinner />
  if (e.error || !e.data) return <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
  return <ExpenseEditor key={e.data.id} businessId={businessId} expense={e.data} />
}
