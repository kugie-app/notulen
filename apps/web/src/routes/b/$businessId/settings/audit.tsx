import { createFileRoute } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { AuditRow, Button, Drawer, EmptyState, PageHeading, PageSpinner, Select, Tabs } from '@notulen/ui'
import { SettingsPage } from '../../../../components/Settings'
import { decodeJsonBytes } from '../../../../lib/api'
import { useAudit } from '../../../../lib/queries'
import type { AuditEntry } from '../../../../lib/types'

export const Route = createFileRoute('/b/$businessId/settings/audit')({ component: AuditPage })

type Who = 'all' | 'user' | 'agent'
const ENTITIES = ['business', 'membership', 'invite', 'account', 'account_mapping', 'journal', 'opening_balance', 'fiscal_year'] as const

/** Paper G4 "Jejak audit": who did what, people and agents. */
function AuditPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const [who, setWho] = useState<Who>('all')
  const [entity, setEntity] = useState<string>('')
  const [open, setOpen] = useState<AuditEntry | null>(null)
  const q = useAudit(businessId, { actor_type: who === 'all' ? undefined : who, entity: entity || undefined })
  const rows = q.data?.pages.flat() ?? []

  const exportCsv = () => {
    const esc = (v: unknown) => `"${String(v ?? '').replace(/"/g, '""')}"`
    const lines = [['time', 'actor_type', 'actor', 'action', 'entity', 'entity_id', 'summary'].join(',')]
    for (const r of rows) lines.push([r.created_at, r.actor_type, r.actor_name, r.action, r.entity, r.entity_id, r.summary].map(esc).join(','))
    const url = URL.createObjectURL(new Blob([lines.join('\n')], { type: 'text/csv;charset=utf-8' }))
    const a = document.createElement('a')
    a.href = url
    a.download = `audit-${new Date().toISOString().slice(0, 10)}.csv`
    a.click()
    URL.revokeObjectURL(url)
  }

  return (
    <SettingsPage wide>
      <PageHeading title={t('settings.audit')} subtitle={t('audit.subtitle')} actions={<Button variant="secondary" size="sm" label={t('audit.export')} disabled={rows.length === 0} onClick={exportCsv} />} />
      <div className="flex items-end justify-between gap-4">
        <Tabs<Who>
          className="border-b-0"
          value={who}
          onChange={setWho}
          options={[
            { value: 'all', label: t('audit.all') },
            { value: 'user', label: t('audit.people') },
            { value: 'agent', label: t('audit.agents') },
          ]}
        />
        <Select
          className="w-56"
          value={entity}
          onChange={setEntity}
          options={[{ value: '', label: t('audit.entity.all') }, ...ENTITIES.map((e) => ({ value: e, label: t(`audit.entity.${e}`) }))]}
        />
      </div>
      <div className="overflow-hidden rounded-[10px] border border-border">
        {q.isPending ? (
          <PageSpinner />
        ) : rows.length === 0 ? (
          <EmptyState className="py-10" title={t('audit.empty')} />
        ) : (
          rows.map((r, i) => (
            <AuditRow
              key={r.id}
              time={formatDate(r.created_at, locale, 'dateTime')}
              actor={r.actor_name || r.actor_type}
              actorKind={r.actor_type === 'agent' ? 'agent' : r.actor_type === 'system' ? 'system' : 'person'}
              action={t(`audit.action.${actionKey(r.action)}`)}
              object={ENTITIES.includes(r.entity as (typeof ENTITIES)[number]) ? t(`audit.entity.${r.entity as (typeof ENTITIES)[number]}`) : r.entity}
              detail={r.summary}
              selected={open?.id === r.id}
              last={i === rows.length - 1}
              onClick={() => setOpen(r)}
            />
          ))
        )}
      </div>
      {q.hasNextPage && <Button variant="ghost" className="self-center" label={t('common.loadMore')} loading={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()} />}
      <Drawer open={Boolean(open)} onClose={() => setOpen(null)} title={t('audit.detail')}>
        {open && (
          <dl className="flex flex-col gap-3 text-[13px]">
            {(
              [
                ['audit.when', formatDate(open.created_at, locale, 'dateTime')],
                ['audit.who', `${open.actor_name} (${open.actor_type})`],
                ['audit.what', `${open.action} · ${open.entity}`],
                ['audit.summary', open.summary],
                ['audit.entityId', open.entity_id ?? '–'],
              ] as const
            ).map(([k, v]) => (
              <div key={k} className="flex flex-col gap-0.5">
                <dt className="text-[12px] text-ink-faint">{t(k)}</dt>
                <dd className="break-all text-ink">{v}</dd>
              </div>
            ))}
            {open.changes && (
              <div className="flex flex-col gap-0.5">
                <dt className="text-[12px] text-ink-faint">{t('audit.changes')}</dt>
                <dd>
                  <pre className="overflow-x-auto rounded-[8px] bg-canvas p-3 font-mono text-[12px] text-ink">{JSON.stringify(decodeJsonBytes(open.changes), null, 2)}</pre>
                </dd>
              </div>
            )}
          </dl>
        )}
      </Drawer>
    </SettingsPage>
  )
}

const knownActions = ['create', 'update', 'delete', 'lock', 'close', 'reverse'] as const
function actionKey(a: string): (typeof knownActions)[number] | 'other' {
  return (knownActions as readonly string[]).includes(a) ? (a as (typeof knownActions)[number]) : 'other'
}
