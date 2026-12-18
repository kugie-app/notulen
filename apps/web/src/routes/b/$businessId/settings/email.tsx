import { createFileRoute } from '@tanstack/react-router'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Badge, Button, cx, EmptyState, PageHeading, PageSpinner, Table, TBody, TD, TH, THead, TR } from '@notulen/ui'
import { SettingsPage, SettingsSection } from '../../../../components/Settings'
import { errorMessage } from '../../../../lib/errors'
import { EMAIL_PAGE, usagePercent, useEmailLog, useEmailUsage, type EmailLogRow } from '../../../../lib/platform'

export const Route = createFileRoute('/b/$businessId/settings/email')({ component: EmailPage })

/** Customer emails sent today against the plan's daily cap, and the log of everything sent. */
function EmailPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  return (
    <SettingsPage wide>
      <PageHeading title={t('email.title')} subtitle={t('email.subtitle')} />
      <Usage businessId={businessId} />
      <Log businessId={businessId} />
    </SettingsPage>
  )
}

function Usage({ businessId }: { businessId: string }) {
  const t = useT()
  const { locale } = useLocale()
  const q = useEmailUsage(businessId)
  if (q.isPending) return <PageSpinner />
  if (q.error) return <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
  const u = q.data
  const pct = usagePercent(u)
  const full = u.sent_today >= u.daily_cap
  return (
    <SettingsSection title={t('email.usage')} description={t('email.usage.desc')}>
      <div className="flex items-baseline gap-2">
        <span className="font-mono text-[24px] font-semibold text-ink">{u.sent_today}</span>
        <span className="text-[14px] text-ink-dim">{t('email.usage.of', { cap: u.daily_cap })}</span>
        {full && <Badge tone="negative">{t('email.usage.full')}</Badge>}
      </div>
      <div className="h-2 overflow-hidden rounded-full bg-raised" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
        <div className={cx('h-full rounded-full', full ? 'bg-negative' : pct >= 80 ? 'bg-warning' : 'bg-ink')} style={{ width: `${pct}%` }} />
      </div>
      <p className="text-[13px] text-ink-faint">{t('email.usage.resets', { time: formatDate(u.resets_at, locale, 'dateTime') })}</p>
    </SettingsSection>
  )
}

const statusTone = { sent: 'positive', queued: 'neutral', failed: 'negative' } as const

function Log({ businessId }: { businessId: string }) {
  const t = useT()
  // Cursor pages: each "load more" asks for rows older than the last one shown.
  const [cursors, setCursors] = useState<string[]>([''])
  return (
    <SettingsSection title={t('email.log')}>
      <div className="overflow-hidden rounded-[10px] border border-border">
        <Table>
          <THead>
            <tr>
              <TH>{t('email.col.date')}</TH>
              <TH>{t('email.col.to')}</TH>
              <TH>{t('email.col.subject')}</TH>
              <TH>{t('email.col.kind')}</TH>
              <TH>{t('email.col.status')}</TH>
            </tr>
          </THead>
          <TBody>
            {cursors.map((c, i) => (
              <LogPage key={c || 'first'} businessId={businessId} before={c} first={i === 0} last={i === cursors.length - 1} onMore={(next) => setCursors((xs) => [...xs, next])} />
            ))}
          </TBody>
        </Table>
      </div>
    </SettingsSection>
  )
}

function LogPage({ businessId, before, first, last, onMore }: { businessId: string; before: string; first: boolean; last: boolean; onMore: (before: string) => void }) {
  const t = useT()
  const { locale } = useLocale()
  const q = useEmailLog(businessId, before)
  if (q.isPending)
    return (
      <tr>
        <td colSpan={5}>
          <PageSpinner />
        </td>
      </tr>
    )
  if (q.error)
    return (
      <tr>
        <td colSpan={5}>
          <EmptyState title={t('error.title')} description={errorMessage(q.error, t)} />
        </td>
      </tr>
    )
  const rows = q.data
  if (first && rows.length === 0)
    return (
      <tr>
        <td colSpan={5}>
          <EmptyState className="py-10" title={t('email.none')} description={t('email.noneBody')} />
        </td>
      </tr>
    )
  const lastRow = rows[rows.length - 1]
  return (
    <>
      {rows.map((r) => (
        <LogRow key={r.id} r={r} locale={locale} />
      ))}
      {last && rows.length === EMAIL_PAGE && lastRow && (
        <tr>
          <td colSpan={5} className="px-5 py-3 text-center">
            <Button size="sm" variant="ghost" label={t('common.loadMore')} onClick={() => onMore(lastRow.created_at)} />
          </td>
        </tr>
      )}
    </>
  )
}

const kindKeys = ['invoice', 'reminder', 'receipt', 'statement'] as const

function LogRow({ r, locale }: { r: EmailLogRow; locale: 'id' | 'en' }) {
  const t = useT()
  const kind = (kindKeys as readonly string[]).includes(r.kind) ? t(`email.kind.${r.kind as (typeof kindKeys)[number]}`) : r.kind
  return (
    <TR>
      <TD muted className="whitespace-nowrap">{formatDate(r.sent_at ?? r.created_at, locale, 'dateTime')}</TD>
      <TD className="max-w-[220px] truncate">{(r.to_addresses ?? []).join(', ')}</TD>
      <TD className="max-w-[320px]">
        <span className="block truncate">{r.subject}</span>
        {r.status === 'failed' && r.error && <span className="block truncate text-[12px] text-negative">{r.error}</span>}
      </TD>
      <TD muted>{kind}</TD>
      <TD>
        <Badge tone={statusTone[r.status]}>{t(`email.status.${r.status}`)}</Badge>
      </TD>
    </TR>
  )
}
