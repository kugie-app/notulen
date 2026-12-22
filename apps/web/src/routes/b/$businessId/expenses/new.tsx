import { createFileRoute } from '@tanstack/react-router'
import { CopySource } from '../../../../components/CopySource'
import { ExpenseEditor } from '../../../../components/expenses/ExpenseEditor'
import { useExpense } from '../../../../lib/expenses'

const str = (v: unknown) => (typeof v === 'string' && v !== '' ? v : undefined)

export const Route = createFileRoute('/b/$businessId/expenses/new')({
  validateSearch: (s: Record<string, unknown>): { contact_id?: string; copy?: string } => ({ contact_id: str(s.contact_id), copy: str(s.copy) }),
  component: NewExpense,
})

function NewExpense() {
  const { businessId } = Route.useParams()
  const s = Route.useSearch()
  const source = useExpense(businessId, s.copy ?? '')
  return (
    <CopySource id={s.copy} query={source}>
      {(doc) => <ExpenseEditor key={s.copy ?? s.contact_id ?? ''} businessId={businessId} expense={null} copyFrom={doc} contactId={s.contact_id} />}
    </CopySource>
  )
}
