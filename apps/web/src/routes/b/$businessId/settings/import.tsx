import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Button, Dialog, EmptyState, PageHeading, PageSpinner, Table, TBody, TD, TH, THead, TR } from '@notulen/ui'
import { Notice } from '../../../../components/AuthLayout'
import { ImportStatusBadge, usePresetText } from '../../../../components/imports/ImportParts'
import { ImportWizard } from '../../../../components/imports/ImportWizard'
import { SettingsPage, SettingsSection } from '../../../../components/Settings'
import { api, biz, isApiError } from '../../../../lib/api'
import { errorMessage } from '../../../../lib/errors'
import { can } from '../../../../lib/grants'
import { importKeys, summaryTotals, useImportPresets, useImports, type DataImport } from '../../../../lib/imports'
import { useSave } from '../../../../lib/mutation'
import { useBusiness } from '../../../../lib/queries'

interface Search {
  id?: string
  new?: boolean
}

export const Route = createFileRoute('/b/$businessId/settings/import')({
  validateSearch: (s: Record<string, unknown>): Search => ({
    id: typeof s.id === 'string' && s.id ? s.id : undefined,
    new: s.new === true || s.new === 'true' || s.new === 1 ? true : undefined,
  }),
  component: ImportPage,
})

/** Pengaturan → Impor data: move books in from spreadsheets, with preview, background commit and undo. */
function ImportPage() {
  const { businessId } = Route.useParams()
  const search = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  const t = useT()
  const { locale } = useLocale()
  const grants = useBusiness(businessId).data?.grants
  const canCreate = can(grants, 'imports', 'create')
  const canUndo = can(grants, 'imports', 'delete')
  const list = useImports(businessId, can(grants, 'imports'))
  const presets = useImportPresets(businessId)
  const text = usePresetText()
  const [undoing, setUndoing] = useState<DataImport | null>(null)
  const open = Boolean(search.id || search.new)
  const close = () => void navigate({ search: {} })

  return (
    <SettingsPage wide>
      <PageHeading
        title={t('settings.import')}
        subtitle={t('imp.subtitle')}
        actions={canCreate && !open && <Button label={t('imp.new')} onClick={() => void navigate({ search: { new: true } })} />}
      />
      {open && (
        <ImportWizard
          key={search.id ?? 'new'}
          businessId={businessId}
          importId={search.id}
          canCreate={canCreate}
          canUndo={canUndo}
          onStarted={(id) => void navigate({ search: { id } })}
          onClose={close}
          onUndo={setUndoing}
        />
      )}
      {!open && (
        <SettingsSection title={t('imp.how')} description={t('imp.how.body')}>
          <ul className="grid grid-cols-1 gap-2 text-[13px] text-ink-dim md:grid-cols-2">
            {(presets.data?.presets ?? []).map((p) => {
              const x = text(p, locale)
              return (
                <li key={p.id} className="rounded-[8px] border border-border px-3.5 py-3">
                  <p className="text-[14px] font-medium text-ink">{x.label}</p>
                  <p className="mt-0.5 text-[12px] leading-4">{x.description}</p>
                </li>
              )
            })}
          </ul>
        </SettingsSection>
      )}
      <SettingsSection title={t('imp.history')}>
        <div className="overflow-hidden rounded-[10px] border border-border">
          {list.isPending ? (
            <PageSpinner />
          ) : list.error ? (
            <EmptyState title={t('error.title')} description={errorMessage(list.error, t)} />
          ) : (list.data ?? []).length === 0 ? (
            <EmptyState title={t('imp.history.empty')} description={t('imp.history.emptyBody')} />
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH>{t('imp.col.when')}</TH>
                  <TH>{t('imp.col.files')}</TH>
                  <TH>{t('imp.col.status')}</TH>
                  <TH align="right">{t('imp.col.created')}</TH>
                  <TH align="right">{t('imp.col.problems')}</TH>
                  <TH />
                </tr>
              </THead>
              <TBody>
                {list.data!.map((imp) => {
                  const tot = summaryTotals(imp.summary)
                  const p = presets.data?.presets.find((x) => x.id === imp.preset)
                  return (
                    <TR key={imp.id} selected={search.id === imp.id}>
                      <TD muted className="text-[13px] whitespace-nowrap">
                        {formatDate(imp.created_at, locale, 'dateTime')}
                      </TD>
                      <TD className="max-w-[320px]">
                        <p className="truncate font-mono text-[13px] text-ink">{(imp.files ?? []).join(', ') || '–'}</p>
                        <p className="truncate text-[12px] text-ink-faint">{text(p, locale).label}</p>
                      </TD>
                      <TD>
                        <ImportStatusBadge status={imp.status} />
                      </TD>
                      <TD align="right" mono>
                        {imp.status === 'uploaded' ? '–' : tot.created}
                      </TD>
                      <TD align="right" mono className={imp.summary.errors > 0 ? 'text-negative' : 'text-ink-dim'}>
                        {imp.status === 'uploaded' ? '–' : imp.summary.errors + imp.summary.warnings}
                      </TD>
                      <TD align="right" className="whitespace-nowrap">
                        <Button size="sm" variant="ghost" label={t('common.open')} onClick={() => void navigate({ search: { id: imp.id } })} />
                        {canUndo && (imp.status === 'committed' || imp.status === 'failed') && <Button size="sm" variant="ghost" label={t('imp.undo')} onClick={() => setUndoing(imp)} />}
                      </TD>
                    </TR>
                  )
                })}
              </TBody>
            </Table>
          )}
        </div>
      </SettingsSection>
      <UndoDialog businessId={businessId} imp={undoing} onClose={() => setUndoing(null)} />
    </SettingsPage>
  )
}

/**
 * Undo voids the import's documents, reverses its journals and removes the
 * masters it created. The API refuses (409 changed_since_import) when someone
 * changed one of those records since; the reason is shown in the dialog.
 */
function UndoDialog({ businessId, imp, onClose }: { businessId: string; imp: DataImport | null; onClose: () => void }) {
  const t = useT()
  const qc = useQueryClient()
  const undo = useSave({
    mutationFn: (v: DataImport, ctx) => api.post<DataImport>(biz(businessId, `/imports/${v.id}/undo`), {}, ctx),
    quietCodes: ['changed_since_import', 'import_undone', 'import_uploaded', 'import_queued', 'import_running', 'stock_already_used', 'reconciled'],
    invalidate: () => [['biz', businessId]],
    success: 'imp.undo.done',
    onSuccess: (next) => {
      qc.setQueryData(importKeys.one(businessId, next.id), next)
      close()
    },
  })
  const close = () => {
    undo.reset()
    onClose()
  }
  const err = undo.error
  const changed = isApiError(err) && err.code === 'changed_since_import'
  return (
    <Dialog
      open={Boolean(imp)}
      onClose={close}
      title={t('imp.undo.title')}
      description={t('imp.undo.body', { files: (imp?.files ?? []).join(', ') })}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={close} />
          <Button variant="danger" label={t('imp.undo')} loading={undo.isPending} disabled={!imp} onClick={() => imp && undo.mutate(imp)} />
        </>
      }
    >
      {err != null && (
        <Notice tone="error">
          <span className="block font-medium">{changed ? t('imp.undo.changedTitle') : t('imp.undo.failed')}</span>
          <span className="block">{errorMessage(err, t)}</span>
          {isApiError(err) && err.message && <span className="mt-1 block font-mono text-[12px] opacity-80">{err.message}</span>}
        </Notice>
      )}
    </Dialog>
  )
}
