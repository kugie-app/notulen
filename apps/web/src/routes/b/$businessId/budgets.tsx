import { useMemo, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Breadcrumb, Button, buttonClasses, cx, EmptyState, formatIDR, MoneyInput, PageContent, PageHeading, PageSpinner, sumAmounts, toCents, TopBar } from '@notulen/ui'
import { BudgetBar } from '../../../components/budgets/Impact'
import { KeyBar } from '../../../components/reimbursements/Shared'
import { SaveButton } from '../../../components/SaveButton'
import { api, biz, isApiError } from '../../../lib/api'
import { requestsChanged } from '../../../lib/approvals'
import { addMonths, budgetChanges, budgetForm, budgetKey, isMonth, thisMonth, useBudgets, type BudgetForm, type BudgetReport, type BudgetRow } from '../../../lib/budgets'
import { can } from '../../../lib/grants'
import { useKeys } from '../../../lib/keys'
import { useSave } from '../../../lib/mutation'
import { useBusiness } from '../../../lib/queries'
import { useReimbursementOptions } from '../../../lib/reimbursements'
import { useUnsaved } from '../../../lib/unsaved'

export const Route = createFileRoute('/b/$businessId/budgets')({
  validateSearch: (s: Record<string, unknown>): { month?: string } => ({ month: isMonth(s.month) ? s.month : undefined }),
  component: Budgets,
})

/** What each department may spend, spent and reserved this month. */
function Budgets() {
  const { businessId } = Route.useParams()
  const month = Route.useSearch().month ?? thisMonth()
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate({ from: Route.fullPath })
  const q = useBudgets(businessId, month)
  const [editing, setEditing] = useState(false)
  const report = q.data
  const name = formatDate(`${month}-01`, locale, 'monthYear')
  const go = (n: number) => {
    const next = addMonths(month, n)
    void navigate({ search: { month: next === thisMonth() ? undefined : next }, replace: true })
  }
  const canEdit = Boolean(report?.can_edit && report.departments.length)
  const edit = canEdit ? () => setEditing(true) : undefined
  useKeys({ arrowleft: () => go(-1), arrowright: () => go(1), e: edit }, !editing)
  if (editing && report) return <Edit key={month} businessId={businessId} report={report} month={name} onClose={() => setEditing(false)} />
  const denied = isApiError(q.error) && q.error.status === 403
  return (
    <div className="flex min-h-full flex-1 flex-col">
      <TopBar className="max-md:px-5" title={<Breadcrumb items={[t('nav.budgets')]} />} actions={edit && <Button size="sm" label={t('budgets.edit')} shortcut="E" onClick={edit} />} />
      <PageContent className="max-md:px-5 max-md:py-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <PageHeading title={t('nav.budgets')} subtitle={t('budgets.subtitle')} />
          <div className="flex h-9 items-center rounded-[8px] border border-border-strong">
            <MonthButton label={t('budgets.prev')} onClick={() => go(-1)} left />
            <p aria-live="polite" className="min-w-[132px] text-center text-[14px] font-medium text-ink">
              {name}
            </p>
            <MonthButton label={t('budgets.next')} onClick={() => go(1)} />
          </div>
        </div>
        {q.isPending ? (
          <PageSpinner />
        ) : !report ? (
          <EmptyState title={t(denied ? 'budgets.denied' : 'error.title')} description={denied ? undefined : t('error.loadFailed')} />
        ) : report.departments.length === 0 ? (
          <NoDepartments businessId={businessId} />
        ) : (
          <Report report={report} onEdit={edit} />
        )}
      </PageContent>
      <KeyBar
        keys={[
          ['← →', t('budgets.key.month')],
          ...(edit ? ([['E', t('budgets.key.edit')]] as Array<[string, string]>) : []),
        ]}
      />
    </div>
  )
}

function MonthButton({ label, onClick, left }: { label: string; onClick: () => void; left?: boolean }) {
  return (
    <button type="button" aria-label={label} title={label} onClick={onClick} className="flex size-9 items-center justify-center rounded-[8px] text-ink-dim hover:bg-canvas hover:text-ink">
      <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden>
        <path d={left ? 'M7.5 2.5L4 6l3.5 3.5' : 'M4.5 2.5L8 6 4.5 9.5'} stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    </button>
  )
}

function NoDepartments({ businessId }: { businessId: string }) {
  const t = useT()
  const settings = can(useBusiness(businessId).data?.grants, 'settings')
  return (
    <div className="rounded-[10px] border border-border">
      <EmptyState
        title={t('budgets.empty.title')}
        description={t('budgets.empty.body')}
        action={
          settings && (
            <Link to="/b/$businessId/settings/departments" params={{ businessId }} className={buttonClasses({ size: 'sm' })}>
              {t('departments.add')}
            </Link>
          )
        }
      />
    </div>
  )
}

const COLS = 'grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 md:grid-cols-[minmax(180px,1fr)_116px_116px_116px_116px_minmax(90px,150px)]'

function Report({ report, onEdit }: { report: BudgetReport; onEdit?: () => void }) {
  const t = useT()
  const { total } = report
  return (
    <>
      {total.budget === null ? (
        <div className="rounded-[10px] border border-border">
          <EmptyState title={t('budgets.start.title')} description={t('budgets.start.body')} action={onEdit && <Button size="sm" label={t('budgets.edit')} onClick={onEdit} />} />
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-3 md:gap-4 xl:grid-cols-4">
          {(['budget', 'spent', 'reserved', 'left'] as const).map((k) => (
            <div key={k} className="flex min-w-0 flex-col gap-1 rounded-[10px] border border-border px-5 py-4 max-sm:px-4 max-sm:py-3">
              <p className="text-[12px] text-ink-dim">{t(`budgets.${k}`)}</p>
              <p className={cx('truncate font-mono text-[20px] leading-7 font-semibold max-sm:text-[14px]', k === 'left' && negative(total.left) ? 'text-negative' : 'text-ink')}>{formatIDR(total[k])}</p>
            </div>
          ))}
        </div>
      )}
      <div className="overflow-hidden rounded-[10px] border border-border">
        <div className={cx(COLS, 'h-8 items-center border-b border-border bg-canvas px-4 text-[12px] text-ink-faint')}>
          <span>{t('budgets.col.name')}</span>
          <span className="hidden text-right md:block">{t('budgets.budget')}</span>
          <span className="hidden text-right md:block">{t('budgets.spent')}</span>
          <span className="hidden text-right md:block">{t('budgets.reserved')}</span>
          <span className="text-right">{t('budgets.left')}</span>
          <span className="hidden md:block">{t('budgets.col.use')}</span>
        </div>
        {report.departments.map((d) => (
          <div key={d.id} className="border-b border-border last:border-b-0">
            <Line row={d} head={d.head_name || t('budgets.head.none')} />
            {d.categories.map((c) => (
              <Line key={c.id} row={c} />
            ))}
          </div>
        ))}
      </div>
      <p className="max-w-[720px] text-[13px] leading-5 text-ink-dim">{t('budgets.note')}</p>
    </>
  )
}

const negative = (v: string | null) => (toCents(v) ?? 0n) < 0n

/** A department (with its head) or one of its categories. */
function Line({ row, head }: { row: BudgetRow; head?: string }) {
  const t = useT()
  const main = head !== undefined
  const used = sumAmounts([row.spent, row.reserved])
  const money = cx('hidden text-right text-[13px] md:block', main && 'font-medium')
  return (
    <div className={cx(COLS, 'items-center px-4', main ? 'min-h-[52px] py-2' : 'min-h-10 border-t border-border py-2 max-md:py-2.5')}>
      <div className={cx('flex min-w-0 flex-col', !main && 'pl-4')}>
        <span className={cx('truncate text-[14px] text-ink', main && 'font-semibold')}>{row.name}</span>
        {main && <span className="truncate text-[12px] text-ink-dim">{head}</span>}
        {row.budget !== null && <span className="text-[12px] text-ink-dim md:hidden">{t('budgets.impact.of', { used: formatIDR(used), budget: formatIDR(row.budget) })}</span>}
      </div>
      {row.budget === null ? <span className="hidden text-right text-[13px] text-ink-dim md:block">{main ? '–' : t('budgets.none')}</span> : <Amount value={row.budget} symbol={false} className={money} />}
      <Amount value={row.spent} symbol={false} className={money} />
      <Amount value={row.reserved} symbol={false} className={money} />
      {row.left === null ? (
        <span className="text-right text-[13px] text-ink-dim">
          <span className="max-md:hidden">–</span>
          <span className="md:hidden">{main ? '' : formatIDR(used)}</span>
        </span>
      ) : (
        <Amount value={row.left} symbol={false} className={cx('text-right text-[13px]', main && 'font-medium', negative(row.left) && 'text-negative')} />
      )}
      {row.budget === null ? <span className="hidden md:block" /> : <BudgetBar used={used} budget={row.budget} className="max-md:col-span-2 max-md:mt-2" />}
    </div>
  )
}

function Edit({ businessId, report, month, onClose }: { businessId: string; report: BudgetReport; month: string; onClose: () => void }) {
  const t = useT()
  const options = useReimbursementOptions(businessId).data
  const [before] = useState(() => budgetForm(report))
  const [form, setForm] = useState<BudgetForm>(before)
  const unsaved = useUnsaved(form)
  const items = useMemo(() => budgetChanges(before, form), [before, form])
  const save = useSave({
    mutationFn: () => api.put(biz(businessId, '/budgets'), { month: report.month, items }),
    invalidate: () => requestsChanged(businessId),
    success: 'budgets.saved',
    inlineFieldErrors: false,
    onSuccess: () => {
      unsaved.markSaved()
      onClose()
    },
  })
  return (
    <div className="flex min-h-full flex-1 flex-col">
      {unsaved.dialog}
      <TopBar
        className="max-md:px-5"
        title={<Breadcrumb items={[t('nav.budgets'), t('budgets.edit')]} />}
        actions={
          <div className="flex items-center gap-2">
            <Button size="sm" variant="ghost" label={t('common.cancel')} onClick={onClose} />
            <SaveButton size="sm" label={t('common.save')} loading={save.isPending} disabled={items.length === 0} onClick={() => save.mutate()} />
          </div>
        }
      />
      <PageContent width="form" className="max-md:px-5 max-md:py-5">
        <PageHeading title={t('budgets.editing', { month })} subtitle={t('budgets.editing.help')} />
        {!options ? (
          <PageSpinner />
        ) : (
          report.departments.map((d) => {
            const known = new Set(options.categories.map((c) => c.id))
            const categories = [...options.categories, ...d.categories.filter((c) => c.budget !== null && !known.has(c.id))]
            return (
              <section key={d.id} aria-label={d.name} className="overflow-hidden rounded-[10px] border border-border">
                <div className="flex items-baseline justify-between gap-4 bg-canvas px-4 py-3">
                  <h2 className="truncate text-[14px] font-semibold text-ink">{d.name}</h2>
                  <Amount value={sumAmounts(categories.map((c) => form[budgetKey(d.id, c.id)]))} className="text-[13px] font-medium" />
                </div>
                {categories.map((c) => {
                  const k = budgetKey(d.id, c.id)
                  return (
                    <div key={c.id} className="flex items-center justify-between gap-4 border-t border-border px-4 py-2">
                      <span className="min-w-0 truncate text-[14px] text-ink">{c.name}</span>
                      <MoneyInput className="w-48 shrink-0" aria-label={`${d.name}, ${c.name}`} placeholder="–" value={form[k] ?? ''} onChange={(v) => setForm((f) => ({ ...f, [k]: v }))} />
                    </div>
                  )
                })}
              </section>
            )
          })
        )}
      </PageContent>
    </div>
  )
}
