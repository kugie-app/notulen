import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useT, type MessageKey } from '@notulen/i18n'
import { cx, EmptyState, PageSpinner, SegmentedControl, Tabs, TopBar } from '@notulen/ui'
import { ActionRow } from '../../../components/actions/ActionRow'
import { today } from '../../../lib/dates'
import { actionState, groupActions, useActions, useDoneActions, type ActionBand, type ActionState } from '../../../lib/actions'

// "dismissed" is a filter of the done tab (Selesai), kept in the URL so old links still open it.
type TabKey = 'open' | 'snoozed' | 'done' | 'dismissed'

export const Route = createFileRoute('/b/$businessId/actions')({
  validateSearch: (s: Record<string, unknown>): { tab?: TabKey } => ({
    tab: s.tab === 'snoozed' || s.tab === 'done' || s.tab === 'dismissed' ? s.tab : undefined,
  }),
  component: ActionsPage,
})

const bandStyle: Record<ActionBand, { label: MessageKey; cls: string }> = {
  late: { label: 'actions.band.late', cls: 'text-negative' },
  soon: { label: 'actions.band.soon', cls: 'text-warning' },
  later: { label: 'actions.band.later', cls: 'text-ink-dim' },
}

const emptyLabel: Record<TabKey, MessageKey> = { open: 'actions.empty.open', snoozed: 'actions.empty.snoozed', done: 'actions.empty.done', dismissed: 'actions.empty.dismissed' }

function ActionsPage() {
  const { businessId } = Route.useParams()
  const { tab = 'open' } = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  const t = useT()
  // One request with snoozed and dismissed items included; the tabs filter it.
  const q = useActions(businessId, true)
  const done = useDoneActions(businessId)
  const all = q.data ?? []
  const byState = (s: ActionState) => all.filter((a) => actionState(a) === s)
  const open = byState('open')
  const dismissed = byState('dismissed')
  const shown = tab === 'done' ? (done.data ?? []) : byState(tab)
  const pending = tab === 'done' ? done.isPending : q.isPending
  const failed = tab === 'done' ? done.error : q.error
  const doneTab = tab === 'done' || tab === 'dismissed'

  return (
    <>
      <TopBar title={t('nav.actions')} />
      <div className="flex flex-1 gap-10 px-8 py-7">
        <div className="flex max-w-[856px] min-w-0 flex-1 flex-col gap-5">
          <div className="flex flex-col gap-1.5">
            <h1 className="text-[22px] leading-[28px] font-semibold tracking-[-0.02em] text-ink">
              {open.length ? t('actions.heading', { n: open.length }) : t('actions.heading.none')}
            </h1>
            <p className="text-[14px] leading-[22px] text-ink-dim">{t('actions.subtitle')}</p>
          </div>
          <Tabs
            value={doneTab ? 'done' : tab}
            onChange={(v) => void navigate({ search: { tab: v === 'open' ? undefined : v } })}
            options={[
              { value: 'open', label: t('actions.tab.open'), count: q.data ? String(open.length) : '' },
              { value: 'snoozed', label: t('actions.tab.snoozed'), count: q.data ? String(byState('snoozed').length) : '' },
              { value: 'done', label: t('actions.tab.done'), count: done.data ? String(done.data.length) : '' },
            ]}
          />
          {doneTab && (
            <SegmentedControl<'done' | 'dismissed'>
              size="sm"
              value={tab === 'dismissed' ? 'dismissed' : 'done'}
              onChange={(v) => void navigate({ search: { tab: v } })}
              options={[
                { value: 'done', label: t('actions.filter.done') },
                { value: 'dismissed', label: t('actions.filter.dismissed', { n: dismissed.length }) },
              ]}
            />
          )}
          {pending ? (
            <PageSpinner />
          ) : failed ? (
            <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
          ) : shown.length === 0 ? (
            <EmptyState title={t(emptyLabel[tab])} description={tab === 'open' ? t('actions.empty.openBody') : undefined} />
          ) : tab === 'open' ? (
            groupActions(shown, today()).map((g, gi) => (
              <section key={g.band} className="flex flex-col gap-2">
                <div className="flex items-center gap-2 px-1">
                  <p className={cx('text-[12px] font-medium', bandStyle[g.band].cls)}>{t(bandStyle[g.band].label)}</p>
                  <p className="font-mono text-[12px] text-ink-faint">{g.items.length}</p>
                </div>
                <div className="flex flex-col overflow-clip rounded-[10px] border border-border">
                  {g.items.map((a, i) => (
                    <ActionRow key={a.key} businessId={businessId} action={a} last={i === g.items.length - 1} highlighted={gi === 0 && i === 0} />
                  ))}
                </div>
              </section>
            ))
          ) : (
            <div className="flex flex-col overflow-clip rounded-[10px] border border-border">
              {shown.map((a, i) => (
                <ActionRow key={a.key} businessId={businessId} action={a} last={i === shown.length - 1} />
              ))}
            </div>
          )}
        </div>
        <aside className="hidden w-[200px] shrink-0 flex-col gap-3.5 pt-1 xl:flex">
          <p className="font-mono text-[11px] leading-[14px] tracking-[0.06em] text-carbon uppercase">{t('actions.how.title')}</p>
          {(
            [
              ['actions.how.do', 'actions.how.doBody'],
              ['actions.how.snooze', 'actions.how.snoozeBody'],
              ['actions.how.off', 'actions.how.offBody'],
            ] as const
          ).map(([h, b]) => (
            <div key={h} className="flex flex-col gap-1">
              <p className="text-[13px] leading-4 font-medium text-ink">{t(h)}</p>
              <p className="text-[12px] leading-[18px] text-ink-dim">{t(b)}</p>
            </div>
          ))}
        </aside>
      </div>
    </>
  )
}
