import { Link, useNavigate } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { useT } from '@notulen/i18n'
import { Breadcrumb, Button, TopBar } from '@notulen/ui'
import { api, biz, isApiError } from '../../lib/api'
import { today } from '../../lib/dates'
import { errorMessage } from '../../lib/errors'
import { blankExpense, expenseKeys, expenseToForm, formToInput, usedLines, useExpenseAttachments, type Attachment, type Expense, type ExpenseForm } from '../../lib/expenses'
import { useSave } from '../../lib/mutation'
import { useBusiness } from '../../lib/queries'
import { useTaxes } from '../../lib/tax'
import { Notice } from '../AuthLayout'
import { ExpenseFields, ExpenseTotals, ReceiptUploads, WithholdingSlips } from './ExpenseFields'

/** "Biaya / <page>" breadcrumb for the top bar. */
export function ExpensesCrumb({ businessId, items }: { businessId: string; items: React.ReactNode[] }) {
  const t = useT()
  return (
    <Breadcrumb
      items={[
        <Link key="e" to="/b/$businessId/expenses" params={{ businessId }} className="hover:text-ink">
          {t('nav.expenses')}
        </Link>,
        ...items,
      ]}
    />
  )
}

const quiet = ['period_locked', 'mapping_missing', 'tax_account_missing', 'expense_void', 'has_payments']

/** Create (expense null) or edit an expense: fields and lines on the left, totals, PPh slips and receipts on the right. */
export function ExpenseEditor({ businessId, expense }: { businessId: string; expense: Expense | null }) {
  const t = useT()
  const navigate = useNavigate()
  const business = useBusiness(businessId).data
  const lockDate = business?.lock_date?.slice(0, 10)
  const taxes = useTaxes(businessId)
  const isWh = (id: string) => Boolean(taxes.data?.find((x) => x.id === id)?.is_withholding)
  const [form, setForm] = useState<ExpenseForm>(() => (expense ? expenseToForm(expense, isWh, today()) : blankExpense(today())))
  // Tax ids are split into PPN and PPh once the tax list has loaded.
  const [split, setSplit] = useState(!expense)
  useEffect(() => {
    if (!split && expense && taxes.data) {
      setForm(expenseToForm(expense, (id) => Boolean(taxes.data.find((x) => x.id === id)?.is_withholding), today()))
      setSplit(true)
    }
  }, [split, expense, taxes.data])
  const existing = useExpenseAttachments(businessId, expense?.id ?? '')
  const [added, setAdded] = useState<Attachment[]>([])
  const set = <K extends keyof ExpenseForm>(k: K, v: ExpenseForm[K]) => setForm((f) => ({ ...f, [k]: v }))
  const locked = Boolean(lockDate && form.date <= lockDate)

  const save = useSave({
    mutationFn: (_: void, ctx) => {
      const body = { ...formToInput(form), attachment_ids: added.map((a) => a.id) }
      return expense ? api.put<Expense>(biz(businessId, `/expenses/${expense.id}`), body) : api.post<Expense>(biz(businessId, '/expenses'), body, ctx)
    },
    invalidate: () => [expenseKeys.all(businessId), ['biz', businessId, 'ledger'], ['biz', businessId, 'actions']],
    success: 'expenses.saved',
    quietCodes: quiet,
    onSuccess: (e) => void navigate({ to: '/b/$businessId/expenses/$expenseId', params: { businessId, expenseId: e.id } }),
  })
  const serverError = isApiError(save.error) && (quiet.includes(save.error.code) || save.error.isInvalid) ? errorMessage(save.error, t) : null
  const removeAttachment = (a: Attachment) => {
    setAdded((xs) => xs.filter((x) => x.id !== a.id))
    void api.delete(biz(businessId, `/attachments/${a.id}`)).then(() => existing.refetch(), () => undefined)
  }

  return (
    <form
      className="flex flex-1 flex-col"
      onSubmit={(e) => {
        e.preventDefault()
        if (!locked && usedLines(form.lines).length > 0) save.mutate()
      }}
    >
      <TopBar
        title={<ExpensesCrumb businessId={businessId} items={[expense ? <span className="font-mono">{expense.number}</span> : t('expenses.new')]} />}
        actions={
          <>
            <Link to={expense ? '/b/$businessId/expenses/$expenseId' : '/b/$businessId/expenses'} params={{ businessId, expenseId: expense?.id ?? '' }} className="text-[13px] text-ink-dim hover:text-ink">
              {t('common.cancel')}
            </Link>
            <Button type="submit" size="sm" label={t('expenses.save')} loading={save.isPending} disabled={locked || usedLines(form.lines).length === 0} />
          </>
        }
      />
      <div className="flex flex-col gap-8 px-8 py-7 xl:flex-row">
        <div className="flex min-w-0 flex-1 flex-col gap-6">
          <ExpenseFields businessId={businessId} form={form} set={set} errors={save.fieldErrors} dateError={locked ? t('expenses.locked') : undefined} />
          {serverError && <Notice tone="error">{serverError}</Notice>}
        </div>
        <div className="flex w-full shrink-0 flex-col gap-4 xl:w-[340px]">
          <ExpenseTotals businessId={businessId} form={form} />
          <WithholdingSlips businessId={businessId} form={form} set={set} />
          <ReceiptUploads businessId={businessId} existing={existing.data ?? []} added={added} onAdd={(a) => setAdded((xs) => [...xs, a])} onRemove={removeAttachment} />
        </div>
      </div>
    </form>
  )
}
