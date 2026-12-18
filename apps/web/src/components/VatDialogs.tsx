import { useState, type ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { Badge, Button, Checkbox, cx, Dialog, Table, TBody, TD, TH, THead, TR, useToast } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { errorMessage } from '../lib/errors'
import { useSave } from '../lib/mutation'
import { downloadFile, vatKeys, type FakturImportResult, type FieldErrorGroup, type VatDoc } from '../lib/vat'
import { ExportErrorList, exportErrorGroups, FilePicker, usePeriodName } from './TaxOutputs'

type ExportMode = 'unnumbered' | 'all' | 'selected'

function Radio({ checked, onChange, label, help, children }: { checked: boolean; onChange: () => void; label: string; help?: string; children?: ReactNode }) {
  return (
    <label className={cx('flex cursor-pointer gap-3 rounded-[10px] border px-4 py-3', checked ? 'border-carbon' : 'border-border hover:border-border-strong')}>
      <input type="radio" checked={checked} onChange={onChange} className="mt-0.5 accent-[var(--color-ink)]" />
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="text-[14px] font-medium text-ink">{label}</span>
        {help && <span className="text-[12px] leading-4 text-ink-dim">{help}</span>}
        {children}
      </span>
    </label>
  )
}

/** Coretax e-Faktur XML export: unnumbered (default), all, or chosen invoices. */
export function ExportDialog({
  businessId,
  period,
  open,
  onClose,
  invoices,
  errorCount,
}: {
  businessId: string
  period: string
  open: boolean
  onClose: () => void
  /** The period's sales invoices (output documents of type sales_invoice). */
  invoices: VatDoc[]
  errorCount: number
}) {
  const t = useT()
  const toast = useToast()
  const [mode, setMode] = useState<ExportMode>('unnumbered')
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState(false)
  const [groups, setGroups] = useState<FieldErrorGroup[] | null>(null)
  const [failure, setFailure] = useState<string | null>(null)

  const close = () => {
    setGroups(null)
    setFailure(null)
    onClose()
  }
  const toggle = (id: string, on: boolean) =>
    setPicked((s) => {
      const n = new Set(s)
      if (on) n.add(id)
      else n.delete(id)
      return n
    })

  const run = async () => {
    if (mode === 'selected' && picked.size === 0) {
      setFailure(t('vat.export.noneSelected'))
      return
    }
    setBusy(true)
    setGroups(null)
    setFailure(null)
    try {
      const query = mode === 'all' ? { all: '1' } : mode === 'selected' ? { invoice_ids: [...picked].join(',') } : {}
      const name = await downloadFile(biz(businessId, `/vat/periods/${period}/coretax.xml`), query, (ct) => `faktur_keluaran_${period}.${ct.includes('zip') ? 'zip' : 'xml'}`)
      toast.show({ tone: 'success', title: t('vat.export.done', { name }) })
      close()
    } catch (e) {
      const g = exportErrorGroups(e)
      if (g) setGroups(g)
      else setFailure(errorMessage(e, t))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog
      open={open}
      onClose={close}
      size="lg"
      title={t('vat.export.title')}
      description={t('vat.export.body')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={close} />
          <Button label={t('vat.export.submit')} loading={busy} onClick={() => void run()} />
        </>
      }
    >
      {groups ? (
        <div className="flex flex-col gap-3">
          <div className="flex flex-col gap-1 rounded-[10px] bg-negative-tint px-4 py-3">
            <p className="text-[14px] font-medium text-negative">{t('vat.export.errors.title')}</p>
            <p className="text-[13px] leading-[18px] text-ink-dim">{t('vat.export.errors.body')}</p>
          </div>
          <ExportErrorList groups={groups} />
        </div>
      ) : (
        <>
          {errorCount > 0 && <p className="rounded-[10px] bg-warning-tint px-4 py-3 text-[13px] leading-[18px] text-warning">{t('vat.export.issuesWarn', { n: errorCount })}</p>}
          <div className="flex flex-col gap-2">
            <Radio checked={mode === 'unnumbered'} onChange={() => setMode('unnumbered')} label={t('vat.export.mode.unnumbered')} help={t('vat.export.mode.unnumbered.help')} />
            <Radio checked={mode === 'all'} onChange={() => setMode('all')} label={t('vat.export.mode.all')} help={t('vat.export.mode.all.help')} />
            <Radio checked={mode === 'selected'} onChange={() => setMode('selected')} label={t('vat.export.mode.selected')} help={t('vat.export.mode.selected.help', { n: picked.size })} />
          </div>
          {mode === 'selected' && (
            <div className="max-h-64 overflow-auto rounded-[10px] border border-border">
              <Table>
                <THead>
                  <tr>
                    <TH className="w-10" />
                    <TH>{t('vat.col.document')}</TH>
                    <TH>{t('vat.col.contact')}</TH>
                    <TH>{t('vat.col.nsfp')}</TH>
                  </tr>
                </THead>
                <TBody>
                  {invoices.map((d) => (
                    <TR key={d.id} onClick={() => toggle(d.id, !picked.has(d.id))}>
                      <TD>
                        <Checkbox checked={picked.has(d.id)} onChange={(v) => toggle(d.id, v)} />
                      </TD>
                      <TD mono>{d.number}</TD>
                      <TD>{d.contact_name}</TD>
                      <TD mono muted>
                        {d.nsfp || <span className="font-sans text-ink-faint">{t('vat.nsfp.none')}</span>}
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </div>
          )}
          <p className="text-[12px] text-ink-faint">{t('vat.export.split')}</p>
        </>
      )}
      {failure && <p className="text-[13px] text-negative">{failure}</p>}
    </Dialog>
  )
}

/** Close (report and lock) or reopen a VAT period. */
export function PeriodActionDialog({
  businessId,
  period,
  action,
  open,
  onClose,
  errorCount,
}: {
  businessId: string
  period: string
  action: 'close' | 'reopen'
  open: boolean
  onClose: () => void
  errorCount: number
}) {
  const t = useT()
  const name = usePeriodName()(period)
  const save = useSave<void, unknown>({
    mutationFn: (_v, ctx) => api.post(biz(businessId, `/vat/periods/${period}/${action}`), {}, ctx),
    invalidate: () => [vatKeys.all(businessId)],
    success: () => t(action === 'close' ? 'vat.closed' : 'vat.reopened', { period: name }),
    onSuccess: onClose,
  })
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t(action === 'close' ? 'vat.close.title' : 'vat.reopen.title', { period: name })}
      description={t(action === 'close' ? 'vat.close.body' : 'vat.reopen.body')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button variant={action === 'close' ? 'inverse' : 'primary'} label={t(action === 'close' ? 'vat.close.confirm' : 'vat.reopen.confirm')} loading={save.isPending} onClick={() => save.mutate()} />
        </>
      }
    >
      {action === 'close' && errorCount > 0 ? <p className="rounded-[10px] bg-warning-tint px-4 py-3 text-[13px] leading-[18px] text-warning">{t('vat.close.issues', { n: errorCount })}</p> : null}
    </Dialog>
  )
}

/** Upload the Coretax output invoice list to record NSFPs on the invoices. */
export function UploadNumbersDialog({ businessId, period, open, onClose }: { businessId: string; period: string; open: boolean; onClose: () => void }) {
  const t = useT()
  const [file, setFile] = useState<File | null>(null)
  const [result, setResult] = useState<FakturImportResult | null>(null)
  const save = useSave<File, FakturImportResult>({
    mutationFn: (f, ctx) => {
      const body = new FormData()
      body.append('file', f)
      return api.post<FakturImportResult>(biz(businessId, `/vat/periods/${period}/faktur-numbers`), body, ctx)
    },
    invalidate: () => [vatKeys.all(businessId), ['biz', businessId, 'sales']],
    quietCodes: ['bad_file', 'file_too_large', 'bad_upload'],
    onSuccess: (r) => setResult(r),
  })
  const close = () => {
    setFile(null)
    setResult(null)
    save.reset()
    onClose()
  }
  const problems = result?.rows.filter((r) => r.result !== 'updated') ?? []
  return (
    <Dialog
      open={open}
      onClose={close}
      size="lg"
      title={t('vat.upload.title')}
      description={t('vat.upload.body')}
      footer={
        result ? (
          <>
            <Button
              variant="ghost"
              label={t('vat.upload.again')}
              onClick={() => {
                setResult(null)
                setFile(null)
              }}
            />
            <Button label={t('common.close')} onClick={close} />
          </>
        ) : (
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={close} />
            <Button label={t('vat.upload.submit')} disabled={!file} loading={save.isPending} onClick={() => file && save.mutate(file)} />
          </>
        )
      }
    >
      {result ? (
        <div className="flex flex-col gap-3">
          <div className="flex flex-wrap gap-2">
            <Badge tone="positive">
              {result.updated} {t('vat.upload.result.updated')}
            </Badge>
            {result.not_found > 0 && (
              <Badge tone="warning">
                {result.not_found} {t('vat.upload.result.not_found')}
              </Badge>
            )}
            {result.invalid > 0 && (
              <Badge tone="negative">
                {result.invalid} {t('vat.upload.result.invalid_nsfp')}
              </Badge>
            )}
          </div>
          {problems.length === 0 ? (
            <p className="text-[13px] text-ink-dim">{t('vat.upload.allDone')}</p>
          ) : (
            <div className="max-h-72 overflow-auto rounded-[10px] border border-border">
              <Table>
                <THead>
                  <tr>
                    <TH className="w-16">{t('vat.upload.col.row')}</TH>
                    <TH>{t('vat.upload.col.reference')}</TH>
                    <TH>{t('vat.col.nsfp')}</TH>
                    <TH>{t('vat.upload.col.result')}</TH>
                  </tr>
                </THead>
                <TBody>
                  {problems.map((r) => (
                    <TR key={r.row}>
                      <TD mono muted>
                        {r.row}
                      </TD>
                      <TD mono>{r.reference || '–'}</TD>
                      <TD mono muted>
                        {r.nsfp || '–'}
                      </TD>
                      <TD>
                        <Badge tone={r.result === 'not_found' ? 'warning' : 'negative'}>{t(`vat.upload.result.${r.result}`)}</Badge>
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </div>
          )}
        </div>
      ) : (
        <>
          <FilePicker file={file} onChange={setFile} disabled={save.isPending} />
          {save.error ? <p className="text-[13px] text-negative">{errorMessage(save.error, t)}</p> : null}
        </>
      )}
    </Dialog>
  )
}
