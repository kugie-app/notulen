import { formatDate, useLocale, useT } from '@notulen/i18n'
import { cx, formatIDR, sumAmounts, toCents } from '@notulen/ui'
import { overBy, percentOf, type Impact } from '../../lib/budgets'
import type { ApprovalStep } from '../../lib/reimbursements'

/** What is used of a budget. */
export function BudgetBar({ used, budget, className }: { used: string; budget: string | null; className?: string }) {
  const over = (toCents(used) ?? 0n) > (toCents(budget) ?? 0n)
  return (
    <div aria-hidden className={cx('flex h-1.5 overflow-hidden rounded-full bg-raised', className)}>
      <span className={over ? 'bg-negative' : 'bg-ink'} style={{ width: `${percentOf(used, budget)}%` }} />
    </div>
  )
}

/** What was used already in grey, then this request; over the budget they share the whole bar. */
function ImpactBar({ i }: { i: Impact }) {
  const whole = i.over ? sumAmounts([i.used, i.this]) : i.budget
  return (
    <div aria-hidden className="flex h-1.5 overflow-hidden rounded-full bg-raised">
      <span className="bg-ink-faint" style={{ width: `${percentOf(i.used, whole)}%` }} />
      <span className={i.over ? 'bg-negative' : 'bg-ink'} style={{ width: `${percentOf(i.this, whole)}%` }} />
    </div>
  )
}

/** For the person asking: whether it fits, without the amounts unless they may see them. */
export function BudgetNote({ budget }: { budget?: Impact[] }) {
  const t = useT()
  if (!budget?.length) return null
  const names = (over: boolean) => budget.filter((b) => b.over === over).map((b) => b.category_name).join(', ')
  const over = names(true)
  const within = names(false)
  return (
    <div className="flex flex-col gap-1 border-t border-border pt-3.5 text-[13px] leading-[18px]">
      {over && <p className="text-warning">{t('budgets.over', { name: over })}</p>}
      {within && <p className="text-ink-dim">{t('budgets.within', { name: within })}</p>}
    </div>
  )
}

/** For approvers: what is left of each budget once they agree. */
export function BudgetImpact({ r, boxed }: { r: { budget?: Impact[]; can: { decide: boolean }; steps: Pick<ApprovalStep, 'status' | 'kind'>[] }; boxed?: boolean }) {
  const t = useT()
  const { locale } = useLocale()
  const rows = (r.budget ?? []).filter((b) => b.budget !== undefined)
  if (rows.length === 0) return null
  const month = formatDate(rows[0]!.month, locale, 'monthYear')
  const passesOn = r.can.decide && rows.some((b) => b.over) && r.steps.some((s) => s.status === 'pending' && s.kind === 'owner')
  return (
    <section className={cx('flex min-w-0 flex-col gap-3.5', boxed && 'rounded-[10px] border border-border p-5')}>
      <h3 className="text-[14px] font-semibold text-ink">{t('budgets.impact', { month })}</h3>
      {rows.map((b) => (
        <div key={b.category_id} className="flex flex-col gap-1.5">
          <div className="flex items-baseline justify-between gap-3 text-[13px]">
            <span className="truncate text-ink">{b.category_name}</span>
            <span className={cx('whitespace-nowrap', b.over ? 'font-medium text-negative' : 'text-ink-dim')}>{b.over ? t('budgets.impact.over', { amount: formatIDR(overBy(b)) }) : t('budgets.impact.left', { amount: formatIDR(b.left) })}</span>
          </div>
          <ImpactBar i={b} />
        </div>
      ))}
      {passesOn && <p className="text-[13px] leading-[18px] text-ink-dim">{t('budgets.overNext')}</p>}
    </section>
  )
}
