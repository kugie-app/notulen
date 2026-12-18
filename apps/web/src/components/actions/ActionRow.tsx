import { useRouter } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { ActionTask, Button, DateInput, Dialog, NavIcon, SnoozeMenu } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { today } from '../../lib/dates'
import { actionHref, actionIcon, actionKeys, actionState, ageOf, snoozeDates, type ActionView } from '../../lib/actions'
import { useSave } from '../../lib/mutation'
import { useActionText } from './useActionText'

/** Snooze, dismiss and restore an action; every change refreshes the list and the sidebar count. */
export function useActionMutations(businessId: string) {
  const t = useT()
  const { locale } = useLocale()
  const invalidate = () => [actionKeys.all(businessId)]
  const patch = (key: string, p: Partial<ActionView>) => (old: unknown) => (Array.isArray(old) ? (old as ActionView[]).map((a) => (a.key === key ? { ...a, ...p } : a)) : old)
  const snooze = useSave({
    mutationFn: (v: { key: string; until: string }) => api.post(biz(businessId, '/actions/snooze'), v),
    optimistic: { queryKey: () => actionKeys.list(businessId, true, locale), update: (old, v) => patch(v.key, { snoozed_until: v.until })(old) },
    invalidate,
    success: (_d, v) => t('actions.snoozed', { date: formatDate(v.until, locale, 'short') }),
  })
  const dismiss = useSave({
    mutationFn: (key: string) => api.post(biz(businessId, '/actions/dismiss'), { key }),
    optimistic: { queryKey: () => actionKeys.list(businessId, true, locale), update: (old, key) => patch(key, { dismissed: true })(old) },
    invalidate,
    success: 'actions.dismissed',
  })
  const restore = useSave({
    mutationFn: (key: string) => api.post(biz(businessId, '/actions/restore'), { key }),
    optimistic: { queryKey: () => actionKeys.list(businessId, true, locale), update: (old, key) => patch(key, { dismissed: false, snoozed_until: undefined })(old) },
    invalidate,
    success: 'actions.restored',
  })
  return { snooze, dismiss, restore }
}

/** One item of the "Perlu tindakan" page (Paper ActionTask with the SnoozeMenu). */
export function ActionRow({ businessId, action, last, highlighted }: { businessId: string; action: ActionView; last: boolean; highlighted?: boolean }) {
  const t = useT()
  const { locale } = useLocale()
  const router = useRouter()
  const text = useActionText()(action)
  const { snooze, dismiss, restore } = useActionMutations(businessId)
  const [picking, setPicking] = useState(false)
  const [date, setDate] = useState('')
  const state = actionState(action)
  const age = state === 'done' ? null : ageOf(action.due_date, today())
  const presets = snoozeDates()
  const href = actionHref(businessId, action.path)
  const tone = action.tone === 'negative' || action.tone === 'warning' ? action.tone : 'neutral'
  const icon = (
    <span className="opacity-80">
      <NavIcon name={actionIcon(action.kind)} />
    </span>
  )
  return (
    <>
      <ActionTask
        title={text.title}
        reason={text.detail}
        area={state === 'done' && action.resolved_at ? [text.area, t('actions.doneAt', { date: formatDate(action.resolved_at.slice(0, 10), locale, 'short') })].filter(Boolean).join(' · ') : text.area || undefined}
        age={age ? t(`actions.age.${age.key}`, { n: age.n }) : undefined}
        tone={tone}
        doLabel={text.label}
        onDo={href ? () => router.history.push(href) : undefined}
        icon={icon}
        highlighted={highlighted}
        last={last}
        state={state === 'done' ? 'done' : state === 'snoozed' ? 'snoozed' : 'open'}
        snoozedUntil={action.snoozed_until ? formatDate(action.snoozed_until, locale, 'short') : undefined}
        onUnsnooze={() => restore.mutate(action.key)}
        snoozeMenu={
          state === 'dismissed' ? (
            <Button variant="secondary" size="sm" label={t('actions.restore')} loading={restore.isPending} onClick={() => restore.mutate(action.key)} />
          ) : (
            <SnoozeMenu
              options={presets.map((p) => ({ key: p.date, label: t(`actions.snooze.${p.key}`), date: formatDate(p.date, locale, 'short') }))}
              onSnooze={(until) => snooze.mutate({ key: action.key, until })}
              onPickDate={() => {
                setDate(presets[2]?.date ?? '')
                setPicking(true)
              }}
              onTurnOff={() => dismiss.mutate(action.key)}
            />
          )
        }
      />
      <Dialog
        open={picking}
        onClose={() => setPicking(false)}
        size="sm"
        title={t('actions.snooze.pickTitle')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setPicking(false)} />
            <Button
              label={t('ui.snooze.button')}
              disabled={!date || date <= today()}
              loading={snooze.isPending}
              onClick={() => snooze.mutateAsync({ key: action.key, until: date }).then(() => setPicking(false), () => undefined)}
            />
          </>
        }
      >
        <DateInput label={t('actions.snooze.date')} value={date} min={presets[0]?.date} onChange={setDate} error={snooze.fieldErrors.until} />
      </Dialog>
    </>
  )
}
