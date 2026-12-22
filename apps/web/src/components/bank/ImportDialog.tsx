import { useEffect, useState } from 'react'
import { formatDate, useLocale, useT, type MessageKey } from '@notulen/i18n'
import { Button, Checkbox, cx, Dialog, formatIDR, Select, Table, TBody, TD, TextField, TH, THead, TR, type SelectOption } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { cleanMapping, mappingComplete, parseCsvPreview, useStatementFormats, type CsvPreview, type ImportPreview, type ImportResult, type StatementMapping } from '../../lib/bank'
import { errorMessage } from '../../lib/errors'
import { useSave } from '../../lib/mutation'
import { Notice } from '../AuthLayout'

const formatLabel: Record<string, MessageKey> = {
  auto: 'bank.import.format.auto',
  mandiri: 'bank.import.format.mandiri',
  mandiri_kopra: 'bank.import.format.mandiriKopra',
  custom: 'bank.import.format.custom',
}

const mapFields: Array<{ key: keyof StatementMapping & string; label: MessageKey; required?: boolean }> = [
  { key: 'date', label: 'bank.import.col.date', required: true },
  { key: 'description', label: 'bank.import.col.description', required: true },
  { key: 'reference', label: 'bank.import.col.reference' },
  { key: 'amount', label: 'bank.import.col.amount' },
  { key: 'dc', label: 'bank.import.col.dc' },
  { key: 'debit', label: 'bank.import.col.debit' },
  { key: 'credit', label: 'bank.import.col.credit' },
  { key: 'balance', label: 'bank.import.col.balance' },
]

const isCsv = (f: File) => /\.(csv|txt)$/i.test(f.name) || f.type.startsWith('text/')

/**
 * Uploads a bank statement (CSV or XLSX) for one account. The bank's format
 * is detected or picked; any other layout is mapped column by column with a
 * preview of the first rows (CSV only: XLSX is read on the server).
 */
export function ImportDialog({ businessId, accountId, accountName, open, onClose }: { businessId: string; accountId: string; accountName: string; open: boolean; onClose: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  const formats = useStatementFormats(businessId)
  const [file, setFile] = useState<File | null>(null)
  const [format, setFormat] = useState('auto')
  const [preview, setPreview] = useState<CsvPreview | null>(null)
  const [mapping, setMapping] = useState<StatementMapping>({ date: '', description: '', decimal_sep: '' })
  const [year, setYear] = useState('')
  const [result, setResult] = useState<ImportResult | null>(null)
  // The server's dry run of the current file and settings; any change clears it.
  const [checked, setChecked] = useState<ImportPreview | null>(null)
  useEffect(() => setChecked(null), [file, format, mapping, year])

  const pick = async (f: File | null) => {
    setFile(f)
    setResult(null)
    setPreview(null)
    if (f && isCsv(f)) setPreview(parseCsvPreview(await f.text()))
  }

  const form = () => {
    const fd = new FormData()
    if (file) fd.append('file', file)
    fd.append('format', format)
    if (format === 'custom') fd.append('mapping', JSON.stringify(cleanMapping(mapping)))
    if (year) fd.append('year', year)
    return fd
  }
  const quietCodes = ['header_not_found', 'invalid_format', 'unreadable', 'no_lines', 'file_too_large', 'bad_upload']
  const check = useSave({
    mutationFn: (_: void, ctx) => api.post<ImportPreview>(biz(businessId, `/bank-accounts/${accountId}/statement-imports?dry_run=1`), form(), ctx),
    quietCodes,
    onSuccess: (r) => setChecked(r),
  })
  const upload = useSave({
    mutationFn: (_: void, ctx) => api.post<ImportResult>(biz(businessId, `/bank-accounts/${accountId}/statement-imports`), form(), ctx),
    invalidate: () => [['biz', businessId, 'ledger', 'bank']],
    quietCodes,
    onSuccess: (r) => setResult(r),
  })

  const close = () => {
    setFile(null)
    setPreview(null)
    setResult(null)
    setChecked(null)
    setFormat('auto')
    check.reset()
    upload.reset()
    onClose()
  }

  const formatOptions: SelectOption[] = (formats.data?.formats ?? ['auto', 'custom']).map((f) => ({ value: f, label: formatLabel[f] ? t(formatLabel[f]) : f.toUpperCase() }))
  const columnOptions: SelectOption[] = [{ value: '', label: t('bank.import.col.none') }, ...(preview?.header ?? []).filter((h) => h !== '').map((h) => ({ value: h, label: h }))]
  const ready = Boolean(file) && (format !== 'custom' || mappingComplete(mapping))
  const failed = upload.error ?? check.error
  const err = failed ? errorMessage(failed, t) : null
  const formatName = (f: string) => (formatLabel[f] ? t(formatLabel[f]!) : f.toUpperCase())

  return (
    <Dialog
      open={open}
      onClose={close}
      size="lg"
      title={t('bank.import.title')}
      description={t('bank.import.help', { account: accountName })}
      footer={
        result ? (
          <Button label={t('common.close')} onClick={close} />
        ) : checked ? (
          <>
            <Button variant="ghost" label={t('bank.import.back')} onClick={() => setChecked(null)} />
            <Button label={t('bank.import.commit', { n: checked.new })} loading={upload.isPending} disabled={checked.new === 0} onClick={() => upload.mutate()} />
          </>
        ) : (
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={close} />
            <Button label={t('bank.import.check')} loading={check.isPending} disabled={!ready} onClick={() => check.mutate()} />
          </>
        )
      }
    >
      {result ? (
        <div className="flex flex-col gap-3">
          <Notice tone="success">{t('bank.import.done', { n: result.rows_imported })}</Notice>
          <dl className="grid grid-cols-2 gap-x-6 gap-y-2 text-[13px]">
            <dt className="text-ink-dim">{t('bank.import.file')}</dt>
            <dd className="truncate font-mono text-ink">{result.file_name}</dd>
            <dt className="text-ink-dim">{t('bank.import.format')}</dt>
            <dd className="text-ink">{formatName(result.format)}</dd>
            <dt className="text-ink-dim">{t('bank.import.rowsRead')}</dt>
            <dd className="font-mono text-ink">{result.rows_read}</dd>
            <dt className="text-ink-dim">{t('bank.import.rowsImported')}</dt>
            <dd className="font-mono text-ink">{result.rows_imported}</dd>
            <dt className="text-ink-dim">{t('bank.import.rowsDuplicate')}</dt>
            <dd className="font-mono text-ink">{result.rows_duplicate}</dd>
            <dt className="text-ink-dim">{t('bank.import.rowsSkipped')}</dt>
            <dd className="font-mono text-ink">{result.skipped}</dd>
          </dl>
          <p className="text-[13px] text-ink-dim">{t('bank.import.next')}</p>
        </div>
      ) : checked ? (
        <div className="flex flex-col gap-3">
          <Notice tone={checked.new === 0 ? 'info' : 'success'}>
            {checked.new === 0 ? t('bank.import.nothingNew') : t('bank.import.previewSummary', { n: checked.new, dup: checked.duplicates })}
          </Notice>
          <p className="text-[13px] text-ink-dim">
            {t('bank.import.detected', { format: formatName(checked.format) })} · {t('bank.import.rowsRead')}: <span className="font-mono">{checked.rows_read}</span>
            {checked.skipped > 0 && (
              <>
                {' '}
                · {t('bank.import.rowsSkipped')}: <span className="font-mono">{checked.skipped}</span>
              </>
            )}
          </p>
          <div className="max-h-72 overflow-auto rounded-[8px] border border-border">
            <Table>
              <THead>
                <tr>
                  <TH className="w-28">{t('bank.import.col.date')}</TH>
                  <TH>{t('bank.import.col.description')}</TH>
                  <TH align="right" className="w-36">
                    {t('bank.import.col.amount')}
                  </TH>
                </tr>
              </THead>
              <TBody>
                {(checked.lines ?? []).map((l) => (
                  <TR key={l.row}>
                    <TD mono className="h-8 text-[12px] whitespace-nowrap">
                      {formatDate(l.date, locale, 'short')}
                    </TD>
                    <TD className={cx('h-8 text-[12px]', l.duplicate && 'text-ink-faint')}>
                      <span className="line-clamp-1">{l.description}</span>
                      {l.duplicate && <span className="text-[11px] text-ink-faint">{t('bank.import.duplicate')}</span>}
                    </TD>
                    <TD align="right" mono className={cx('h-8 text-[12px]', l.duplicate && 'text-ink-faint')}>
                      {formatIDR(l.amount, { symbol: false })}
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          </div>
          {err && <Notice tone="error">{err}</Notice>}
        </div>
      ) : (
        <>
          <label className="flex cursor-pointer items-center gap-3 rounded-[8px] border border-dashed border-border-strong bg-canvas px-4 py-3.5 text-[13px] hover:border-ink">
            <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden className="shrink-0">
              <path d="M4 2.5h6l2.5 2.5v8.5H4zM6 8h4.5M6 10.5h3" stroke="#6D6C6B" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            <span className="flex min-w-0 flex-1 flex-col">
              <span className="truncate font-mono text-ink">{file ? file.name : t('bank.import.pick')}</span>
              <span className="text-[12px] text-ink-faint">{file ? `${Math.max(1, Math.round(file.size / 1024))} KB` : t('bank.import.pick.help')}</span>
            </span>
            <span className="text-ink-dim">{file ? t('bank.import.change') : t('bank.import.browse')}</span>
            <input type="file" accept=".csv,.txt,.xlsx" className="sr-only" onChange={(e) => void pick(e.target.files?.[0] ?? null)} />
          </label>
          <div className="grid grid-cols-2 gap-3">
            <Select label={t('bank.import.format')} value={format} onChange={setFormat} options={formatOptions} helper={t('bank.import.format.help')} />
            <TextField label={t('bank.import.year')} value={year} inputMode="numeric" placeholder={String(new Date().getFullYear())} onChange={(e) => setYear(e.target.value.replace(/\D/g, '').slice(0, 4))} helper={t('bank.import.year.help')} />
          </div>
          {format === 'custom' && (
            <div className="flex flex-col gap-3">
              {file && !preview && <Notice>{t('bank.import.noPreview')}</Notice>}
              <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
                {mapFields.map((m) =>
                  preview ? (
                    <Select
                      key={m.key}
                      label={t(m.label)}
                      value={(mapping[m.key] as string | undefined) ?? ''}
                      onChange={(v) => setMapping((o) => ({ ...o, [m.key]: v }))}
                      options={columnOptions}
                    />
                  ) : (
                    <TextField key={m.key} label={t(m.label)} value={(mapping[m.key] as string | undefined) ?? ''} onChange={(e) => setMapping((o) => ({ ...o, [m.key]: e.target.value }))} />
                  ),
                )}
              </div>
              <div className="grid grid-cols-2 gap-3 lg:grid-cols-3">
                <TextField label={t('bank.import.dateFormat')} placeholder="DD/MM/YYYY" value={mapping.date_format ?? ''} onChange={(e) => setMapping((o) => ({ ...o, date_format: e.target.value }))} />
                <Select<'' | ',' | '.'>
                  label={t('bank.import.decimalSep')}
                  value={mapping.decimal_sep ?? ''}
                  onChange={(v) => setMapping((o) => ({ ...o, decimal_sep: v }))}
                  options={[
                    { value: '', label: t('bank.import.decimalSep.auto') },
                    { value: ',', label: '1.234,56' },
                    { value: '.', label: '1,234.56' },
                  ]}
                />
                <div className="flex items-end pb-2">
                  <Checkbox checked={Boolean(mapping.negate_amount)} onChange={(v) => setMapping((o) => ({ ...o, negate_amount: v }))} label={t('bank.import.negate')} />
                </div>
              </div>
              {!mappingComplete(mapping) && <p className="text-[12px] text-ink-faint">{t('bank.import.mappingHelp')}</p>}
            </div>
          )}
          {preview && preview.header.length > 0 && (
            <div className="flex flex-col gap-2">
              <p className="text-[12px] text-ink-faint">{t('bank.import.preview', { row: preview.headerRow })}</p>
              <div className="max-h-64 overflow-auto rounded-[8px] border border-border">
                <Table>
                  <THead>
                    <tr>
                      {preview.header.map((h, i) => (
                        <TH key={i} className="whitespace-nowrap">
                          {h}
                        </TH>
                      ))}
                    </tr>
                  </THead>
                  <TBody>
                    {preview.rows.map((r, ri) => (
                      <TR key={ri}>
                        {preview.header.map((_, ci) => (
                          <TD key={ci} mono className="h-8 text-[12px] whitespace-nowrap">
                            {r[ci] ?? ''}
                          </TD>
                        ))}
                      </TR>
                    ))}
                  </TBody>
                </Table>
              </div>
            </div>
          )}
          {err && <Notice tone="error">{err}</Notice>}
        </>
      )}
    </Dialog>
  )
}
