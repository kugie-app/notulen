import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useRef, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Badge, Button, Checkbox, cx, DateInput, Dialog, EmptyState, PageSpinner, Select, Spinner, TextField, type SelectOption } from '@notulen/ui'
import { Notice } from '../AuthLayout'
import { api, biz, isApiError } from '../../lib/api'
import { errorMessage, fieldErrors } from '../../lib/errors'
import {
  assignedSheets,
  cleanColumns,
  importKeys,
  IMPORT_ENTITIES,
  isBusy,
  mappingFields,
  sortIssues,
  summaryTotals,
  useImport,
  useImportLog,
  useImportPresets,
  useImportPreview,
  wizardStep,
  type DataImport,
  type FieldSpec,
  type ImportOptions,
  type ImportPreset,
  type SheetAssignment,
  type WizardStep,
} from '../../lib/imports'
import { useSave } from '../../lib/mutation'
import { FilePicker, ImportStatusBadge, IssueTable, StepHeader, SummaryTable, useEntityLabel, useFieldLabel, usePresetText } from './ImportParts'

const STEP_NO: Record<WizardStep, number> = { source: 1, mapping: 2, preview: 3, running: 4, result: 4 }

/**
 * The import wizard (A2 layout: numbered steps down the page, the current
 * one open). Source → mapping (when the API could not place a sheet, or the
 * generic preset) → preview → commit (background job, polled) → result.
 */
export function ImportWizard({
  businessId,
  importId,
  canCreate,
  canUndo,
  onStarted,
  onClose,
  onUndo,
}: {
  businessId: string
  importId?: string
  canCreate: boolean
  canUndo: boolean
  onStarted: (id: string) => void
  onClose: () => void
  onUndo: (imp: DataImport) => void
}) {
  const t = useT()
  const presets = useImportPresets(businessId)
  const imp = useImport(businessId, importId)
  const qc = useQueryClient()
  const status = imp.data?.status
  // The list polls on its own; refresh it (and everything the import touched) the moment this one finishes.
  const prevStatus = useRef(status)
  useEffect(() => {
    const was = prevStatus.current
    prevStatus.current = status
    if (was && isBusy(was) && (status === 'committed' || status === 'failed')) void qc.invalidateQueries({ queryKey: ['biz', businessId] })
  }, [status, businessId, qc])
  const [mapped, setMapped] = useState(false)
  const [editMapping, setEditMapping] = useState(false)
  useEffect(() => {
    setMapped(false)
    setEditMapping(false)
  }, [importId])

  if (importId && imp.isPending) return <PageSpinner />
  if (importId && imp.error) return <EmptyState title={t('error.title')} description={errorMessage(imp.error, t)} />
  const data = importId ? imp.data : undefined
  let step = wizardStep(data, mapped)
  if (editMapping && step === 'preview') step = 'mapping'
  const preset = presets.data?.presets.find((p) => p.id === data?.preset)
  const n = STEP_NO[step]
  const state = (k: number): 'done' | 'current' | 'todo' => (k < n ? 'done' : k === n ? 'current' : 'todo')

  return (
    <div className="flex flex-col gap-6 rounded-[10px] border border-border p-5">
      <div className="flex flex-col gap-3">
        <StepHeader n={1} state={state(1)} title={t('imp.step.source')} aside={data && <SourceAside imp={data} preset={preset} />} />
        {step === 'source' && <SourceStep businessId={businessId} presets={presets.data?.presets} loading={presets.isPending} canCreate={canCreate} onStarted={onStarted} onCancel={onClose} />}
      </div>
      <div className="flex flex-col gap-3">
        <StepHeader n={2} state={state(2)} title={t('imp.step.mapping')} aside={data && step !== 'mapping' && t('imp.mapping.aside', { n: assignedSheets(data).length, total: data.sheets.length })} />
        {step === 'mapping' && data && (
          <MappingStep
            businessId={businessId}
            imp={data}
            fields={presets.data?.fields ?? {}}
            canEdit={canCreate}
            onDone={() => {
              setMapped(true)
              setEditMapping(false)
            }}
          />
        )}
      </div>
      <div className="flex flex-col gap-3">
        <StepHeader n={3} state={state(3)} title={t('imp.step.preview')} />
        {step === 'preview' && data && <PreviewStep businessId={businessId} imp={data} order={preset?.entities} canCreate={canCreate} onEditMapping={() => setEditMapping(true)} />}
      </div>
      <div className="flex flex-col gap-3">
        <StepHeader n={4} state={step === 'result' && data?.status !== 'failed' ? 'done' : state(4)} title={t('imp.step.commit')} aside={data && n === 4 && <ImportStatusBadge status={data.status} />} />
        {step === 'running' && data && (
          <div className="flex items-center gap-3 rounded-[8px] bg-canvas px-4 py-3 text-[13px] text-ink-dim">
            <Spinner />
            {t(data.status === 'queued' ? 'imp.running.queued' : 'imp.running.body')}
          </div>
        )}
        {step === 'result' && data && <ResultStep businessId={businessId} imp={data} order={preset?.entities} canUndo={canUndo} onUndo={onUndo} onClose={onClose} canRetry={canCreate} />}
      </div>
    </div>
  )
}

function SourceAside({ imp, preset }: { imp: DataImport; preset: ImportPreset | undefined }) {
  const { locale } = useLocale()
  const text = usePresetText()
  return (
    <span className="truncate">
      {text(preset, locale).label} · <span className="font-mono">{(imp.files ?? []).join(', ')}</span>
    </span>
  )
}

// ---- step 1: preset, files, dates ----

function SourceStep({
  businessId,
  presets,
  loading,
  canCreate,
  onStarted,
  onCancel,
}: {
  businessId: string
  presets: ImportPreset[] | undefined
  loading: boolean
  canCreate: boolean
  onStarted: (id: string) => void
  onCancel: () => void
}) {
  const t = useT()
  const { locale } = useLocale()
  const text = usePresetText()
  const qc = useQueryClient()
  const [preset, setPreset] = useState('')
  const [files, setFiles] = useState<File[]>([])
  const [opening, setOpening] = useState('')
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const upload = useSave({
    mutationFn: (_: void, ctx) => {
      const fd = new FormData()
      for (const f of files) fd.append('file', f)
      if (preset) fd.append('preset', preset)
      if (opening) fd.append('opening_date', opening)
      if (from) fd.append('from', from)
      if (to) fd.append('to', to)
      return api.post<DataImport>(biz(businessId, '/imports'), fd, ctx)
    },
    quietCodes: ['bad_upload'],
    onSuccess: (imp) => {
      qc.setQueryData(importKeys.one(businessId, imp.id), imp)
      void qc.invalidateQueries({ queryKey: importKeys.list(businessId) })
      onStarted(imp.id)
    },
  })
  if (loading) return <PageSpinner />
  const fe = fieldErrors(upload.error, t)
  const options: Array<ImportPreset | undefined> = [undefined, ...(presets ?? [])]
  return (
    <div className="flex flex-col gap-4 pl-7">
      <div role="radiogroup" aria-label={t('imp.preset')} className="grid grid-cols-1 gap-2 lg:grid-cols-2">
        {options.map((p) => {
          const id = p?.id ?? ''
          const { label, description } = text(p, locale)
          const on = preset === id
          return (
            <button
              key={id || 'auto'}
              type="button"
              role="radio"
              aria-checked={on}
              onClick={() => setPreset(id)}
              className={cx('flex flex-col gap-1 rounded-[8px] border px-3.5 py-3 text-left', on ? 'border-ink bg-canvas' : 'border-border hover:border-border-strong')}
            >
              <span className="flex items-center gap-2 text-[14px] font-medium text-ink">
                <span className={cx('size-3.5 shrink-0 rounded-full border', on ? 'border-[4px] border-ink' : 'border-border-strong')} />
                {label}
              </span>
              <span className="pl-5.5 text-[12px] leading-4 text-ink-dim">{description}</span>
            </button>
          )
        })}
      </div>
      <FilePicker files={files} onChange={setFiles} />
      {fe.file && <Notice tone="error">{fe.file}</Notice>}
      <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
        <DateInput label={t('imp.opening')} helper={t('imp.opening.help')} value={opening} onChange={setOpening} error={fe.opening_date} />
        <DateInput label={t('imp.from')} helper={t('imp.range.help')} value={from} onChange={setFrom} error={fe.from} />
        <DateInput label={t('imp.to')} value={to} onChange={setTo} error={fe.to} min={from || undefined} />
      </div>
      {isApiError(upload.error) && upload.error.code === 'bad_upload' && <Notice tone="error">{t('imp.files.badUpload')}</Notice>}
      <div className="flex justify-end gap-2">
        <Button variant="ghost" label={t('common.cancel')} onClick={onCancel} />
        <Button label={t('imp.upload')} loading={upload.isPending} disabled={!canCreate || files.length === 0} onClick={() => upload.mutate()} />
      </div>
    </div>
  )
}

// ---- step 2: sheet → entity, column overrides ----

function MappingStep({
  businessId,
  imp,
  fields,
  canEdit,
  onDone,
}: {
  businessId: string
  imp: DataImport
  fields: Record<string, FieldSpec>
  canEdit: boolean
  onDone: () => void
}) {
  const t = useT()
  const qc = useQueryClient()
  const entityLabel = useEntityLabel()
  const fieldLabel = useFieldLabel()
  const [sheets, setSheets] = useState<SheetAssignment[]>(imp.sheets)
  const [open, setOpen] = useState<number | null>(null)
  const [pickColumns, setPickColumns] = useState(false)
  useEffect(() => setSheets(imp.sheets), [imp.sheets])

  const save = useSave({
    mutationFn: (v: SheetAssignment[]) =>
      api.put<DataImport>(biz(businessId, `/imports/${imp.id}/mapping`), {
        sheets: v.map((s) => ({ file_no: s.file_no, file: s.file, sheet: s.sheet, entity: s.entity, spec_id: s.spec_id, layout: s.layout, date_order: s.date_order, columns: cleanColumns(s.columns) })),
      }),
    onSuccess: (next) => {
      qc.setQueryData(importKeys.one(businessId, imp.id), next)
      void qc.invalidateQueries({ queryKey: importKeys.preview(businessId, imp.id) })
      // The API guesses the title row of a sheet it could not place, so its
      // columns can be picked from a list. Stay here when no column matched yet so
      // the person can pick them.
      const unmatched = next.sheets.findIndex((x) => x.entity !== '' && Object.keys(x.matched ?? {}).length === 0)
      if (unmatched >= 0) {
        setOpen(unmatched)
        setPickColumns(true)
      } else onDone()
    },
  })
  const entityOptions: SelectOption[] = [{ value: '', label: t('imp.mapping.skip') }, ...IMPORT_ENTITIES.filter((e) => fields[e]).map((e) => ({ value: e, label: entityLabel(e) }))]
  const set = (i: number, patch: Partial<SheetAssignment>) => setSheets((xs) => xs.map((s, j) => (j === i ? { ...s, ...patch } : s)))
  const none = sheets.every((s) => s.entity === '')
  const fe = fieldErrors(save.error, t)

  return (
    <div className="flex flex-col gap-3 pl-7">
      <p className="text-[13px] text-ink-dim">{t(pickColumns ? 'imp.mapping.pickColumns' : imp.sheets.some((s) => s.entity !== '') ? 'imp.mapping.help' : 'imp.mapping.needed')}</p>
      <div className="overflow-hidden rounded-[8px] border border-border">
        {sheets.map((s, i) => {
          const spec = s.entity ? fields[s.entity] : undefined
          const flds = mappingFields(spec)
          const headerOptions: SelectOption[] = [{ value: '', label: t('imp.mapping.auto') }, ...(s.headers ?? []).filter(Boolean).map((h) => ({ value: h, label: h }))]
          return (
            <div key={`${s.file_no}-${s.sheet}`} className={cx('flex flex-col gap-3 px-4 py-3', i < sheets.length - 1 && 'border-b border-border')}>
              <div className="flex items-center gap-3">
                <div className="flex min-w-0 flex-1 flex-col">
                  <p className="truncate text-[14px] font-medium text-ink">{s.sheet}</p>
                  <p className="truncate font-mono text-[12px] text-ink-faint">
                    {s.file}
                    {(s.headers ?? []).length > 0 && ` · ${t('imp.mapping.rows', { n: s.rows })}`}
                  </p>
                </div>
                {s.spec_id && s.entity && <Badge tone="positive">{t('imp.mapping.detected')}</Badge>}
                <Select className="w-56" value={s.entity} onChange={(v) => set(i, { entity: v, columns: {}, spec_id: undefined })} options={entityOptions} disabled={!canEdit} error={fe[`sheets.${i}.entity`]} />
                {s.entity && flds.length > 0 && <Button size="sm" variant="ghost" label={open === i ? t('imp.mapping.hideColumns') : t('imp.mapping.columns')} onClick={() => setOpen(open === i ? null : i)} />}
              </div>
              {open === i && s.entity && (s.headers ?? []).length === 0 && (
                <div className="flex flex-col gap-2">
                  <p className="text-[12px] text-ink-faint">{t('imp.mapping.typeTitles')}</p>
                  <div className="grid grid-cols-2 gap-x-3 gap-y-2 lg:grid-cols-3">
                    {flds.map((f) => (
                      <TextField key={f} label={fieldLabel(f)} value={s.columns?.[f] ?? ''} placeholder={t('imp.mapping.titlePlaceholder')} onChange={(e) => set(i, { columns: { ...(s.columns ?? {}), [f]: e.target.value } })} disabled={!canEdit} />
                    ))}
                  </div>
                </div>
              )}
              {open === i && s.entity && (s.headers ?? []).length > 0 && (
                <div className="grid grid-cols-2 gap-x-3 gap-y-2 lg:grid-cols-3">
                  {flds.map((f) => (
                    <Select
                      key={f}
                      label={fieldLabel(f)}
                      value={s.columns?.[f] ?? ''}
                      onChange={(v) => set(i, { columns: { ...(s.columns ?? {}), [f]: v } })}
                      options={s.matched?.[f] && !s.columns?.[f] ? headerOptions.map((o) => (o.value === '' ? { ...o, label: t('imp.mapping.autoFound', { header: s.matched![f]! }) } : o)) : headerOptions}
                      disabled={!canEdit}
                    />
                  ))}
                </div>
              )}
            </div>
          )
        })}
      </div>
      <div className="flex justify-end gap-2">
        <AddFilesButton businessId={businessId} imp={imp} disabled={!canEdit} />
        <Button label={t('imp.mapping.save')} loading={save.isPending} disabled={!canEdit || none} onClick={() => save.mutate(sheets)} />
      </div>
    </div>
  )
}

/** POST /imports/{id}/files: more files for an import that is not committed yet. */
export function AddFilesButton({ businessId, imp, disabled }: { businessId: string; imp: DataImport; disabled?: boolean }) {
  const t = useT()
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const [files, setFiles] = useState<File[]>([])
  const add = useSave({
    mutationFn: (_: void, ctx) => {
      const fd = new FormData()
      for (const f of files) fd.append('file', f)
      return api.post<DataImport>(biz(businessId, `/imports/${imp.id}/files`), fd, ctx)
    },
    success: 'imp.files.added',
    onSuccess: (next) => {
      qc.setQueryData(importKeys.one(businessId, imp.id), next)
      void qc.invalidateQueries({ queryKey: importKeys.preview(businessId, imp.id) })
      void qc.invalidateQueries({ queryKey: importKeys.list(businessId) })
      setFiles([])
      setOpen(false)
    },
  })
  const fe = fieldErrors(add.error, t)
  return (
    <>
      <Button variant="secondary" label={t('imp.files.add')} disabled={disabled} onClick={() => setOpen(true)} />
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        title={t('imp.files.add')}
        description={t('imp.files.add.body')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setOpen(false)} />
            <Button label={t('imp.files.add.submit')} loading={add.isPending} disabled={files.length === 0} onClick={() => add.mutate()} />
          </>
        }
      >
        <FilePicker files={files} onChange={setFiles} />
        {fe.file && <Notice tone="error">{fe.file}</Notice>}
      </Dialog>
    </>
  )
}

// ---- step 3: dry run ----

function PreviewStep({ businessId, imp, order, canCreate, onEditMapping }: { businessId: string; imp: DataImport; order?: string[]; canCreate: boolean; onEditMapping: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  const qc = useQueryClient()
  const entityLabel = useEntityLabel()
  const preview = useImportPreview(businessId, imp.id, true)
  const [skipInvalid, setSkipInvalid] = useState(Boolean(imp.options.skip_invalid))
  const [level, setLevel] = useState<'all' | 'error' | 'warning'>('all')
  const issues = useMemo(() => sortIssues(preview.data?.issues), [preview.data])
  const shown = issues.filter((i) => level === 'all' || i.level === level)
  const commit = useSave({
    mutationFn: (opts: ImportOptions, ctx) => api.post<DataImport>(biz(businessId, `/imports/${imp.id}/commit`), { options: opts }, ctx),
    quietCodes: ['file_has_errors', 'nothing_to_import'],
    onSuccess: (next) => {
      qc.setQueryData(importKeys.one(businessId, imp.id), next)
      void qc.invalidateQueries({ queryKey: importKeys.list(businessId) })
    },
  })
  const skippedSheets = imp.sheets.filter((s) => s.entity === '')
  const s = preview.data?.summary
  const totals = summaryTotals(s)
  const errors = issues.filter((i) => i.level === 'error').length
  const warnings = issues.filter((i) => i.level === 'warning').length

  return (
    <div className="flex flex-col gap-4 pl-7">
      {preview.isPending ? (
        <div className="flex items-center gap-3 rounded-[8px] bg-canvas px-4 py-3 text-[13px] text-ink-dim">
          <Spinner />
          {t('imp.preview.running')}
        </div>
      ) : preview.error ? (
        <Notice tone="error">{errorMessage(preview.error, t)}</Notice>
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-x-6 gap-y-1 text-[13px]">
            <span className="text-ink">{t('imp.preview.willCreate', { n: totals.created })}</span>
            <span className="text-ink-dim">{t('imp.preview.existing', { n: totals.existing })}</span>
            <span className={errors ? 'text-negative' : 'text-ink-dim'}>{t('imp.preview.errors', { n: errors })}</span>
            <span className={warnings ? 'text-warning' : 'text-ink-dim'}>{t('imp.preview.warnings', { n: warnings })}</span>
          </div>
          <SummaryTable summary={s} order={order} />
          {skippedSheets.length > 0 && (
            <p className="text-[12px] text-ink-faint">
              {t('imp.preview.skippedSheets', { sheets: skippedSheets.map((x) => x.sheet).join(', ') })}
            </p>
          )}
          {issues.length > 0 && (
            <div className="flex flex-col gap-2">
              <div className="flex items-center justify-between gap-3">
                <p className="text-[14px] font-medium text-ink">{t('imp.preview.issues')}</p>
                <Select<'all' | 'error' | 'warning'>
                  className="w-44"
                  value={level}
                  onChange={setLevel}
                  options={[
                    { value: 'all', label: t('imp.level.all') },
                    { value: 'error', label: t('imp.level.error') },
                    { value: 'warning', label: t('imp.level.warning') },
                  ]}
                />
              </div>
              <IssueTable issues={shown} />
            </div>
          )}
          {(preview.data?.sheets ?? []).some((x) => x.sample.length > 0) && (
            <details className="text-[13px]">
              <summary className="cursor-pointer text-ink-dim">{t('imp.preview.samples')}</summary>
              <div className="mt-2 flex flex-col gap-3">
                {(preview.data?.sheets ?? [])
                  .filter((x) => x.sample.length > 0)
                  .map((x) => (
                    <div key={`${x.file_no}-${x.sheet}`} className="flex flex-col gap-1">
                      <p className="text-[12px] text-ink-faint">
                        {x.sheet} · {entityLabel(x.entity)}
                      </p>
                      <div className="overflow-auto rounded-[8px] border border-border">
                        <table className="w-full text-left font-mono text-[12px]">
                          <thead className="bg-canvas text-ink-faint">
                            <tr>
                              {Object.keys(x.sample[0]!).map((k) => (
                                <th key={k} className="px-3 py-1.5 font-normal whitespace-nowrap">
                                  {k}
                                </th>
                              ))}
                            </tr>
                          </thead>
                          <tbody>
                            {x.sample.map((r, ri) => (
                              <tr key={ri} className="border-t border-border">
                                {Object.keys(x.sample[0]!).map((k) => (
                                  <td key={k} className="px-3 py-1.5 whitespace-nowrap text-ink">
                                    {r[k] ?? ''}
                                  </td>
                                ))}
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                    </div>
                  ))}
              </div>
            </details>
          )}
        </>
      )}
      <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1 text-[13px]">
        <dt className="text-ink-dim">{t('imp.opening')}</dt>
        <dd className="text-ink">{imp.options.opening_date ? formatDate(imp.options.opening_date, locale) : t('imp.none')}</dd>
        <dt className="text-ink-dim">{t('imp.range')}</dt>
        <dd className="text-ink">
          {imp.options.from || imp.options.to ? `${imp.options.from ? formatDate(imp.options.from, locale) : '…'} – ${imp.options.to ? formatDate(imp.options.to, locale) : '…'}` : t('imp.range.all')}
        </dd>
      </dl>
      <Checkbox checked={skipInvalid} onChange={setSkipInvalid} disabled={!canCreate} label={t('imp.skipInvalid')} description={t('imp.skipInvalid.help')} />
      {commit.error != null && <Notice tone="error">{isApiError(commit.error) && commit.error.code === 'file_has_errors' ? t('imp.commit.hasErrors') : errorMessage(commit.error, t)}</Notice>}
      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="ghost" label={t('imp.mapping.edit')} disabled={!canCreate} onClick={onEditMapping} />
        <AddFilesButton businessId={businessId} imp={imp} disabled={!canCreate} />
        <Button variant="secondary" label={t('imp.preview.refresh')} disabled={preview.isFetching} onClick={() => void preview.refetch()} />
        <Button
          label={t('imp.commit')}
          loading={commit.isPending}
          disabled={!canCreate || preview.isPending || (errors > 0 && !skipInvalid)}
          onClick={() => commit.mutate({ ...imp.options, skip_invalid: skipInvalid })}
        />
      </div>
    </div>
  )
}

// ---- step 4: result ----

function ResultStep({
  businessId,
  imp,
  order,
  canUndo,
  canRetry,
  onUndo,
  onClose,
}: {
  businessId: string
  imp: DataImport
  order?: string[]
  canUndo: boolean
  canRetry: boolean
  onUndo: (imp: DataImport) => void
  onClose: () => void
}) {
  const t = useT()
  const { locale } = useLocale()
  const qc = useQueryClient()
  const log = useImportLog(businessId, imp.id, !isBusy(imp.status))
  const entries = useMemo(() => sortIssues(log.data), [log.data])
  const totals = summaryTotals(imp.summary)
  const retry = useSave({
    mutationFn: (_: void, ctx) => api.post<DataImport>(biz(businessId, `/imports/${imp.id}/commit`), { options: imp.options }, ctx),
    onSuccess: (next) => {
      qc.setQueryData(importKeys.one(businessId, imp.id), next)
      void qc.invalidateQueries({ queryKey: importKeys.list(businessId) })
    },
  })
  return (
    <div className="flex flex-col gap-4 pl-7">
      {imp.status === 'failed' ? (
        <Notice tone="error">
          {t('imp.result.failed')} {imp.error && <span className="font-mono text-[12px]">{imp.error}</span>}
        </Notice>
      ) : imp.status === 'undone' ? (
        <Notice>{t('imp.result.undone', { date: imp.undone_at ? formatDate(imp.undone_at, locale, 'dateTime') : '' })}</Notice>
      ) : (
        <Notice tone="success">{t('imp.result.done', { n: totals.created, failed: totals.failed })}</Notice>
      )}
      <SummaryTable summary={imp.summary} order={order} created="imp.col.created" />
      <div className="flex flex-col gap-2">
        <p className="text-[14px] font-medium text-ink">{t('imp.log')}</p>
        {log.isPending ? <PageSpinner /> : entries.length === 0 ? <p className="text-[13px] text-ink-dim">{t('imp.log.empty')}</p> : <IssueTable issues={entries} max={500} />}
      </div>
      <div className="flex justify-end gap-2">
        {imp.status === 'failed' && canRetry && <Button variant="secondary" label={t('imp.retry')} loading={retry.isPending} onClick={() => retry.mutate()} />}
        {(imp.status === 'committed' || imp.status === 'failed') && canUndo && <Button variant="danger" label={t('imp.undo')} onClick={() => onUndo(imp)} />}
        <Button label={t('imp.done')} onClick={onClose} />
      </div>
    </div>
  )
}
