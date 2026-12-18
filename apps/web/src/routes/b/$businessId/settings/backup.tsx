import { createFileRoute } from '@tanstack/react-router'
import { formatDate, useLocale, useT, type MessageKey } from '@notulen/i18n'
import { Badge, Button, buttonClasses, EmptyState, PageHeading, PageSpinner, Spinner, Table, TBody, TD, TH, THead, TR, type BadgeTone } from '@notulen/ui'
import { SettingsPage, SettingsSection } from '../../../../components/Settings'
import { api, biz } from '../../../../lib/api'
import { errorMessage } from '../../../../lib/errors'
import { can } from '../../../../lib/grants'
import { formatBytes, importKeys, useExports, type DataExport } from '../../../../lib/imports'
import { useSave } from '../../../../lib/mutation'
import { useBusiness } from '../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/settings/backup')({ component: BackupPage })

const TONE: Record<DataExport['status'], BadgeTone> = { queued: 'warning', running: 'warning', ready: 'positive', failed: 'negative' }

const INCLUDED: MessageKey[] = ['backup.included.books', 'backup.included.documents', 'backup.included.masters', 'backup.included.files', 'backup.included.settings', 'backup.included.manifest']

/** Pengaturan → Cadangan & ekspor: a full export of the business as a ZIP, and what the platform backs up nightly. */
function BackupPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const canCreate = can(grants, 'backups', 'create')
  const list = useExports(businessId, can(grants, 'backups'))
  const busy = (list.data ?? []).some((e) => e.status === 'queued' || e.status === 'running')
  const request = useSave({
    mutationFn: (_: void, ctx) => api.post<DataExport>(biz(businessId, '/exports'), {}, ctx),
    invalidate: () => [importKeys.exports(businessId)],
    success: 'backup.requested',
  })

  return (
    <SettingsPage wide>
      <PageHeading
        title={t('settings.backup')}
        subtitle={t('backup.subtitle')}
        actions={canCreate && <Button label={t('backup.request')} loading={request.isPending} disabled={busy} onClick={() => request.mutate()} />}
      />
      <SettingsSection title={t('backup.included')} description={t('backup.included.body')}>
        <ul className="flex flex-col gap-1.5 text-[13px] text-ink">
          {INCLUDED.map((k) => (
            <li key={k} className="flex gap-2">
              <span className="mt-[7px] size-1 shrink-0 rounded-full bg-ink-faint" />
              {t(k)}
            </li>
          ))}
        </ul>
        <p className="text-[13px] text-ink-dim">{t('backup.restore')}</p>
      </SettingsSection>
      <SettingsSection title={t('backup.exports')} description={t('backup.exports.body')}>
        <div className="overflow-hidden rounded-[10px] border border-border">
          {list.isPending ? (
            <PageSpinner />
          ) : list.error ? (
            <EmptyState title={t('error.title')} description={errorMessage(list.error, t)} />
          ) : (list.data ?? []).length === 0 ? (
            <EmptyState title={t('backup.empty')} description={t('backup.emptyBody')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH>{t('backup.col.requested')}</TH>
                  <TH>{t('backup.col.status')}</TH>
                  <TH align="right">{t('backup.col.rows')}</TH>
                  <TH align="right">{t('backup.col.size')}</TH>
                  <TH />
                </tr>
              </THead>
              <TBody>
                {list.data!.map((e) => {
                  const rows = Object.values(e.counts ?? {}).reduce((a, b) => a + b, 0)
                  return (
                    <TR key={e.id}>
                      <TD className="whitespace-nowrap">
                        <p className="text-[14px] text-ink">{formatDate(e.created_at, locale, 'dateTime')}</p>
                        {e.finished_at && <p className="text-[12px] text-ink-faint">{t('backup.finished', { date: formatDate(e.finished_at, locale, 'dateTime') })}</p>}
                      </TD>
                      <TD>
                        <span className="flex items-center gap-2">
                          <Badge tone={TONE[e.status]}>{t(`backup.status.${e.status}`)}</Badge>
                          {(e.status === 'queued' || e.status === 'running') && <Spinner size={12} />}
                        </span>
                        {e.status === 'failed' && e.error && <p className="mt-1 max-w-[320px] truncate font-mono text-[12px] text-negative">{e.error}</p>}
                      </TD>
                      <TD align="right" mono muted>
                        {e.status === 'ready' ? rows.toLocaleString(locale === 'id' ? 'id-ID' : 'en-US') : '–'}
                      </TD>
                      <TD align="right" mono muted>
                        {e.size_bytes > 0 ? formatBytes(e.size_bytes, locale) : '–'}
                      </TD>
                      <TD align="right">
                        {e.status === 'ready' && e.url ? (
                          <a href={e.url} className={buttonClasses({ size: 'sm', variant: 'secondary' })} download>
                            {t('backup.download')}
                          </a>
                        ) : null}
                      </TD>
                    </TR>
                  )
                })}
              </TBody>
            </Table>
          )}
        </div>
        <p className="text-[12px] text-ink-faint">{t('backup.linkExpiry')}</p>
      </SettingsSection>
      <SettingsSection title={t('backup.platform')} description={t('backup.platform.body')} />
    </SettingsPage>
  )
}
