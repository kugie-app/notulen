import { useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Breadcrumb, Button, DateInput, Dialog, Drawer, EmptyState, PageContent, PageHeading, PageSpinner, Switch, Table, TBody, TD, TextField, TH, THead, TopBar, TR } from '@notulen/ui'
import { ExpenseFields, ExpenseTotals } from '../../../../components/expenses/ExpenseFields'
import { ExpenseTabs } from '../../../../components/expenses/ExpenseTabs'
import { api, biz } from '../../../../lib/api'
import { today } from '../../../../lib/dates'
import { blankExpense, expenseKeys, expenseToForm, formToInput, linesSubtotal, useRecurringExpenses, type Expense, type ExpenseForm, type Recurring, type RecurringInput } from '../../../../lib/expenses'
import { can } from '../../../../lib/grants'
import { useSave } from '../../../../lib/mutation'
import { useBusiness } from '../../../../lib/queries'
import { useTaxes } from '../../../../lib/tax'

export const Route = createFileRoute('/b/$businessId/expenses/recurring')({ component: RecurringPage })

function RecurringPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const list = useRecurringExpenses(businessId)
  const [editing, setEditing] = useState<Recurring | 'new' | null>(null)
  const [deleting, setDeleting] = useState<Recurring | null>(null)
  const [running, setRunning] = useState('')
  const canCreate = can(grants, 'expenses', 'create')
  const canEdit = can(grants, 'expenses', 'edit')
  const run = useSave({
    mutationFn: (id: string) => api.post<Expense>(biz(businessId, `/recurring-expenses/${id}/run`), {}),
    invalidate: () => [expenseKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: (e) => t('expenses.rec.ran', { number: e.number }),
    onSuccess: (e) => void navigate({ to: '/b/$businessId/expenses/$expenseId', params: { businessId, expenseId: e.id } }),
  })
  const remove = useSave({
    mutationFn: (id: string) => api.delete(biz(businessId, `/recurring-expenses/${id}`)),
    invalidate: () => [expenseKeys.recurring(businessId)],
    success: 'expenses.rec.deleted',
    onSuccess: () => setDeleting(null),
  })
  const newButton = canCreate ? <Button size="sm" label={t('expenses.rec.new')} onClick={() => setEditing('new')} /> : undefined
  const rows = list.data ?? []

  return (
    <>
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="e" to="/b/$businessId/expenses" params={{ businessId }} className="hover:text-ink">
                {t('nav.expenses')}
              </Link>,
              t('expenses.tab.recurring'),
            ]}
          />
        }
        actions={newButton}
      />
      <PageContent>
        <PageHeading title={t('nav.expenses')} subtitle={t('expenses.rec.subtitle')} />
        <ExpenseTabs businessId={businessId} />
        <div className="overflow-x-auto rounded-[10px] border border-border">
          {list.isPending ? (
            <PageSpinner />
          ) : list.error ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : rows.length === 0 ? (
            <EmptyState title={t('expenses.rec.empty')} description={t('expenses.rec.emptyBody')} action={newButton} />
          ) : (
            <Table className="min-w-[860px]">
              <THead>
                <tr>
                  <TH>{t('expenses.rec.name')}</TH>
                  <TH className="w-44">{t('expenses.rec.day')}</TH>
                  <TH className="w-32">{t('expenses.rec.nextRun')}</TH>
                  <TH className="w-32">{t('expenses.rec.lastRun')}</TH>
                  <TH align="right" className="w-36">
                    {t('expenses.rec.amount')}
                  </TH>
                  <TH className="w-24" />
                  <TH className="w-56" />
                </tr>
              </THead>
              <TBody>
                {rows.map((r) => (
                  <TR key={r.id}>
                    <TD className="text-[13px]">
                      <span className="block max-w-[280px] truncate">{r.name}</span>
                      {r.last_error && <span className="block max-w-[280px] truncate text-[12px] text-negative">{t('expenses.rec.error', { error: r.last_error })}</span>}
                    </TD>
                    <TD muted className="text-[13px]">
                      {t('expenses.rec.monthly', { day: r.day_of_month })}
                    </TD>
                    <TD muted className="text-[13px]">
                      {r.active ? formatDate(r.next_run, locale, 'short') : '—'}
                    </TD>
                    <TD muted className="text-[13px]">
                      {r.last_run_at ? formatDate(r.last_run_at, locale, 'short') : '—'}
                    </TD>
                    <TD align="right" mono>
                      <Amount value={templateAmount(r)} symbol={false} />
                    </TD>
                    <TD>{r.active ? <Badge tone="positive">{t('expenses.rec.active')}</Badge> : <Badge tone="faint">{t('expenses.rec.paused')}</Badge>}</TD>
                    <TD align="right">
                      <div className="flex justify-end gap-1">
                        {canCreate && <Button variant="ghost" size="sm" label={t('expenses.rec.run')} loading={run.isPending && running === r.id} onClick={() => (setRunning(r.id), run.mutate(r.id))} />}
                        {canEdit && <Button variant="ghost" size="sm" label={t('common.edit')} onClick={() => setEditing(r)} />}
                        {can(grants, 'expenses', 'delete') && <Button variant="ghost" size="sm" className="!text-negative" label={t('expenses.rec.delete')} onClick={() => setDeleting(r)} />}
                      </div>
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </div>
      </PageContent>
      {editing && <RecurringDrawer businessId={businessId} recurring={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
      <Dialog
        open={deleting !== null}
        onClose={() => setDeleting(null)}
        size="sm"
        title={t('expenses.rec.delete.title')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setDeleting(null)} />
            <Button variant="danger" label={t('expenses.rec.delete')} loading={remove.isPending} onClick={() => deleting && remove.mutate(deleting.id)} />
          </>
        }
      >
        <p className="text-[14px] text-ink-dim">{t('expenses.rec.delete.body')}</p>
      </Dialog>
    </>
  )
}

/** Sum of the template's line amounts (before tax). */
function templateAmount(r: Recurring): string {
  return linesSubtotal((r.template.lines ?? []).map((l) => ({ key: '', account_id: null, description: '', amount: l.amount ?? '0', vat_id: null, pph_id: null, ppn_creditable: true })))
}

function RecurringDrawer({ businessId, recurring, onClose }: { businessId: string; recurring: Recurring | null; onClose: () => void }) {
  const t = useT()
  const taxes = useTaxes(businessId)
  const isWh = (id: string) => Boolean(taxes.data?.find((x) => x.id === id)?.is_withholding)
  const [meta, setMeta] = useState({
    name: recurring?.name ?? '',
    day_of_month: String(recurring?.day_of_month ?? new Date().getDate()),
    start_date: (recurring?.next_run ?? today()).slice(0, 10),
    end_date: (recurring?.end_date ?? '').slice(0, 10),
    active: recurring?.active ?? true,
  })
  const [form, setForm] = useState<ExpenseForm>(() => (recurring ? expenseToForm(recurring.template, isWh, today()) : blankExpense(today())))
  const set = <K extends keyof ExpenseForm>(k: K, v: ExpenseForm[K]) => setForm((f) => ({ ...f, [k]: v }))
  const save = useSave({
    mutationFn: () => {
      const body: RecurringInput = {
        name: meta.name,
        template: { ...formToInput(form), due_date: '', withholding_slips: [], attachment_ids: [] },
        day_of_month: Number(meta.day_of_month) || 0,
        start_date: meta.start_date,
        end_date: meta.end_date,
        active: meta.active,
      }
      return recurring ? api.put(biz(businessId, `/recurring-expenses/${recurring.id}`), body) : api.post(biz(businessId, '/recurring-expenses'), body)
    },
    invalidate: () => [expenseKeys.recurring(businessId)],
    success: 'expenses.rec.saved',
    onSuccess: onClose,
  })
  // Template errors come back as template.<field>; the shared fields expect <field>.
  const errors = Object.fromEntries(Object.entries(save.fieldErrors).map(([k, v]) => [k.replace(/^template\./, ''), v]))
  return (
    <Drawer
      open
      onClose={onClose}
      width={880}
      title={recurring ? t('expenses.rec.edit') : t('expenses.rec.new')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} onClick={() => save.mutate()} />
        </>
      }
    >
      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        <TextField label={t('expenses.rec.name')} value={meta.name} onChange={(e) => setMeta((m) => ({ ...m, name: e.target.value }))} error={save.fieldErrors.name} />
        <TextField
          label={t('expenses.rec.day')}
          inputMode="numeric"
          value={meta.day_of_month}
          onChange={(e) => setMeta((m) => ({ ...m, day_of_month: e.target.value.replace(/\D/g, '').slice(0, 2) }))}
          helper={t('expenses.rec.day.help')}
          error={save.fieldErrors.day_of_month}
        />
        <DateInput label={recurring ? t('expenses.rec.nextRun') : t('expenses.rec.start')} value={meta.start_date} onChange={(v) => setMeta((m) => ({ ...m, start_date: v }))} />
        <DateInput label={t('expenses.rec.end')} value={meta.end_date} min={meta.start_date} onChange={(v) => setMeta((m) => ({ ...m, end_date: v }))} helper={t('expenses.rec.end.help')} />
      </div>
      <div className="flex items-center gap-2.5">
        <Switch checked={meta.active} onChange={(v) => setMeta((m) => ({ ...m, active: v }))} label={t('expenses.rec.active')} />
        <span className="text-[13px] text-ink">{meta.active ? t('expenses.rec.active') : t('expenses.rec.paused')}</span>
      </div>
      <p className="mt-2 text-[14px] font-semibold text-ink">{t('expenses.rec.template')}</p>
      <ExpenseFields businessId={businessId} form={form} set={set} errors={errors} template />
      <ExpenseTotals businessId={businessId} form={form} />
    </Drawer>
  )
}
