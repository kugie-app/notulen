import { createFileRoute } from '@tanstack/react-router'
import { ExpenseEditor } from '../../../../components/expenses/ExpenseEditor'

export const Route = createFileRoute('/b/$businessId/expenses/new')({ component: NewExpense })

function NewExpense() {
  const { businessId } = Route.useParams()
  return <ExpenseEditor businessId={businessId} expense={null} />
}
