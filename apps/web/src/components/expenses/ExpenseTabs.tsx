import { Link, useRouterState } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { Badge, Tab } from '@notulen/ui'
import { expenseStatusTone, isOverdue, type ExpenseStatus } from '../../lib/expenses'
import { today } from '../../lib/dates'

/** "Daftar biaya | Biaya berulang" tabs under the expenses heading. */
export function ExpenseTabs({ businessId }: { businessId: string }) {
  const t = useT()
  const path = useRouterState({ select: (s) => s.location.pathname })
  const recurring = path.endsWith('/expenses/recurring')
  return (
    <div className="flex gap-6 border-b border-border">
      <Link to="/b/$businessId/expenses" params={{ businessId }}>
        <Tab label={t('expenses.tab.list')} active={!recurring} />
      </Link>
      <Link to="/b/$businessId/expenses/recurring" params={{ businessId }}>
        <Tab label={t('expenses.tab.recurring')} active={recurring} />
      </Link>
    </div>
  )
}

export function ExpenseStatusBadge({ status, dueDate }: { status: ExpenseStatus; dueDate?: string | null }) {
  const t = useT()
  if (isOverdue({ status, due_date: dueDate ?? null }, today())) return <Badge status="overdue" label={t('expenses.status.overdue')} />
  return <Badge tone={expenseStatusTone(status)}>{t(`expenses.status.${status}`)}</Badge>
}
