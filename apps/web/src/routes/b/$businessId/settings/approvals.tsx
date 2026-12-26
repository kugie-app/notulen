import { Fragment, useEffect, useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { Button, cx, formatIDR, MoneyInput, PageHeading, PageSpinner, Switch } from '@notulen/ui'
import { SaveButton } from '../../../../components/SaveButton'
import { SettingsPage, SettingsSection, ToggleRow } from '../../../../components/Settings'
import { api, biz } from '../../../../lib/api'
import { can } from '../../../../lib/grants'
import { useSave } from '../../../../lib/mutation'
import { useBusiness } from '../../../../lib/queries'
import { addTier, rmbKeys, STEP_KINDS, toggleStep, useApprovalSettings, type ApprovalSettings, type Tier } from '../../../../lib/reimbursements'
import { useUnsaved } from '../../../../lib/unsaved'

export const Route = createFileRoute('/b/$businessId/settings/approvals')({ component: ApprovalRules })

/** Who has to approve, by amount. */
function ApprovalRules() {
  const { businessId } = Route.useParams()
  const t = useT()
  const canEdit = can(useBusiness(businessId).data?.grants, 'settings', 'edit')
  const saved = useApprovalSettings(businessId).data
  const [form, setForm] = useState<ApprovalSettings | null>(null)
  useEffect(() => {
    // An older server doesn't know the newer settings for the minutes between the two releases.
    if (saved) setForm({ ...saved, purchase_tiers: saved.purchase_tiers ?? [], over_budget_owner: saved.over_budget_owner ?? true, remind_approvers: saved.remind_approvers ?? true })
  }, [saved])
  const unsaved = useUnsaved(form, form !== null)
  const save = useSave({
    mutationFn: (v: ApprovalSettings) => api.put<ApprovalSettings>(biz(businessId, '/approval-settings'), v),
    invalidate: () => [rmbKeys.settings(businessId), rmbKeys.all(businessId)],
    success: 'rules.saved',
    onSuccess: () => unsaved.markSaved(),
  })
  if (!form) return <PageSpinner />
  const change = (p: Partial<ApprovalSettings>) => {
    save.reset()
    setForm({ ...form, ...p })
  }
  const filled = (tiers: Tier[]) => tiers.map((x) => ({ ...x, up_to: x.up_to === '' ? '0' : x.up_to }))
  const submit = () => save.mutate({ ...form, reimbursement_tiers: filled(form.reimbursement_tiers), purchase_tiers: filled(form.purchase_tiers) })
  return (
    <SettingsPage>
      {unsaved.dialog}
      <PageHeading title={t('settings.approvals')} subtitle={t('rules.subtitle')} actions={canEdit && <SaveButton size="sm" label={t('common.save')} loading={save.isPending} onClick={submit} />} />
      {(['reimbursement_tiers', 'purchase_tiers'] as const).map((k) => (
        <SettingsSection
          key={k}
          title={t(k === 'purchase_tiers' ? 'rules.purchase' : 'rules.reimbursement')}
          actions={canEdit && <Button size="sm" variant="secondary" label={t('rules.add')} disabled={form[k].length >= 10} onClick={() => change({ [k]: addTier(form[k]) })} />}
        >
          <Tiers tiers={form[k]} canEdit={canEdit} onChange={(x) => change({ [k]: x })} error={(i, f) => save.fieldErrors[`${k}.${i}.${f}`]} />
        </SettingsSection>
      ))}
      <SettingsSection title={t('rules.other')}>
        <div className="flex flex-col gap-3">
          <ToggleRow title={t('rules.overBudget')} description={t('rules.overBudget.help')} control={<Switch label={t('rules.overBudget')} disabled={!canEdit} checked={form.over_budget_owner} onChange={(v) => change({ over_budget_owner: v })} />} />
          <ToggleRow title={t('rules.remind')} description={t('rules.remind.help')} control={<Switch label={t('rules.remind')} disabled={!canEdit} checked={form.remind_approvers} onChange={(v) => change({ remind_approvers: v })} />} />
          <ToggleRow
            title={t('rules.receipt')}
            description={t('rules.receipt.help')}
            control={<MoneyInput className="w-44 shrink-0" aria-label={t('rules.receipt')} disabled={!canEdit} value={form.receipt_required_over} onChange={(v) => change({ receipt_required_over: v || '0' })} error={save.fieldErrors.receipt_required_over} />}
          />
        </div>
        <p className="text-[13px] leading-5 text-ink-dim">{t('rules.note')}</p>
      </SettingsSection>
    </SettingsPage>
  )
}

/** One list of limits: each amount and who approves up to it. The last row has no limit. */
function Tiers({ tiers, canEdit, onChange, error }: { tiers: Tier[]; canEdit: boolean; onChange: (x: Tier[]) => void; error: (i: number, field: string) => string | undefined }) {
  const t = useT()
  const patch = (i: number, p: Partial<Tier>) => onChange(tiers.map((x, j) => (j === i ? { ...x, ...p } : x)))
  return (
    <div className="rounded-[10px] border border-border">
      {tiers.map((tier, i) => {
        const last = i === tiers.length - 1
        const before = tiers[i - 1]?.up_to
        return (
          <div key={i} className="flex flex-wrap items-center gap-x-6 gap-y-3 border-b border-border px-4 py-3 last:border-b-0">
            <div className="flex w-[260px] items-center gap-3 text-[14px] text-ink">
              {last ? (
                before === undefined ? t('rules.any') : t('rules.above', { amount: before ? formatIDR(before) : '…' })
              ) : (
                <>
                  <span className="shrink-0">{t('rules.upTo')}</span>
                  <MoneyInput className="flex-1" aria-label={t('rules.upTo')} disabled={!canEdit} value={tier.up_to} onChange={(v) => patch(i, { up_to: v })} error={error(i, 'up_to')} />
                </>
              )}
            </div>
            <div className="flex flex-1 flex-col gap-1">
              <div className="flex flex-wrap items-center gap-2">
                {STEP_KINDS.map((k, n) => {
                  const on = tier.steps.includes(k)
                  return (
                    <Fragment key={k}>
                      {n > 0 && <span aria-hidden className="text-ink-faint">→</span>}
                      <button
                        type="button"
                        aria-pressed={on}
                        disabled={!canEdit}
                        onClick={() => patch(i, { steps: toggleStep(tier.steps, k) })}
                        className={cx('h-7 rounded-[6px] border px-2.5 text-[13px]', on ? 'border-transparent bg-raised font-medium text-ink' : 'border-dashed border-border-strong text-ink-dim enabled:hover:text-ink')}
                      >
                        {t(`rmb.kind.${k}`)}
                      </button>
                    </Fragment>
                  )
                })}
              </div>
              {error(i, 'steps') && <p className="text-[12px] text-negative">{error(i, 'steps')}</p>}
            </div>
            {canEdit && !last && (
              <button type="button" aria-label={t('rules.remove')} title={t('rules.remove')} className="flex size-6 items-center justify-center rounded-[6px] text-ink-faint hover:bg-raised hover:text-ink" onClick={() => onChange(tiers.filter((_, j) => j !== i))}>
                ×
              </button>
            )}
          </div>
        )
      })}
    </div>
  )
}
