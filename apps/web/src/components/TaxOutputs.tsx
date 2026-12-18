import { Menu, MenuButton, MenuItem, MenuItems } from '@headlessui/react'
import { useRouter } from '@tanstack/react-router'
import { useRef, useState, type MouseEvent, type ReactNode } from 'react'
import { formatDate, hasKey, useLocale, useT, type MessageKey } from '@notulen/i18n'
import { Badge, Button, buttonClasses, cx, useToast } from '@notulen/ui'
import { isApiError } from '../lib/api'
import { downloadReport } from '../lib/download'
import { errorMessage } from '../lib/errors'
import { appHref, fieldKey, groupExportErrors, type FieldErrorGroup } from '../lib/vat'

// Shared pieces of the tax output screens (SPT Masa PPN, PPh).

/** "Desember 2026" for a YYYY-MM period. */
export function PeriodName({ period, className }: { period: string; className?: string }) {
  const { locale } = useLocale()
  return <span className={className}>{formatDate(`${period}-01`, locale, 'monthYear')}</span>
}

export function usePeriodName(): (period: string) => string {
  const { locale } = useLocale()
  return (period) => formatDate(`${period}-01`, locale, 'monthYear')
}

/**
 * A link to an API deep link path ("/sales/invoices/<id>") inside the
 * business. The target screens belong to other modules, so the path is
 * pushed as-is rather than through the typed route tree.
 */
export function DocLink({ businessId, path, children, className }: { businessId: string; path: string; children: ReactNode; className?: string }) {
  const router = useRouter()
  const href = appHref(businessId, path)
  const onClick = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
    e.preventDefault()
    e.stopPropagation()
    router.history.push(href)
  }
  return (
    <a href={href} onClick={onClick} className={cx('text-ink underline-offset-2 hover:underline', className)}>
      {children}
    </a>
  )
}

/** The label of a Coretax field path, or the path itself. */
export function useFieldLabel(): (field: string) => string {
  const t = useT()
  return (field) => {
    const k = fieldKey(field)
    return k && hasKey(k) ? t(k) : field
  }
}

/** The message for an error code, or the code itself. */
export function useCodeMessage(): (code: string) => string {
  const t = useT()
  return (code) => {
    const k = `error.${code}`
    return hasKey(k) ? t(k) : code
  }
}

/** A 422 from the Coretax or BPPU export, grouped per document. */
export function ExportErrorList({ groups }: { groups: FieldErrorGroup[] }) {
  const t = useT()
  const label = useFieldLabel()
  const message = useCodeMessage()
  return (
    <div className="flex max-h-[50vh] flex-col overflow-auto rounded-[10px] border border-border">
      {groups.map((g) => (
        <div key={g.document || '-'} className="flex flex-col gap-1 border-b border-border px-4 py-3 last:border-b-0">
          <p className={cx('text-[13px] font-medium text-ink', g.document && 'font-mono')}>{g.document || t('vat.export.errors.business')}</p>
          <ul className="flex flex-col gap-0.5">
            {g.errors.map((e) => (
              <li key={e.field} className="text-[13px] leading-[18px] text-ink-dim">
                <span className="text-ink">{label(e.field)}</span>: {message(e.code)}
              </li>
            ))}
          </ul>
        </div>
      ))}
    </div>
  )
}

/** Field errors of an export failure, or null when the error is not a 422 with fields. */
export function exportErrorGroups(err: unknown): FieldErrorGroup[] | null {
  if (!isApiError(err) || !err.isInvalid || Object.keys(err.fields).length === 0) return null
  return groupExportErrors(err.fields)
}

/** A file input styled as a secondary button, with the chosen name beside it. */
export function FilePicker({ file, onChange, accept = '.csv,.xlsx,.xls', disabled }: { file: File | null; onChange: (f: File | null) => void; accept?: string; disabled?: boolean }) {
  const t = useT()
  const ref = useRef<HTMLInputElement>(null)
  return (
    <div className="flex items-center gap-3">
      <input ref={ref} type="file" accept={accept} className="hidden" onChange={(e) => onChange(e.target.files?.[0] ?? null)} disabled={disabled} />
      <Button variant="secondary" size="sm" label={t('vat.upload.pick')} onClick={() => ref.current?.click()} disabled={disabled} />
      <span className={cx('min-w-0 truncate text-[13px]', file ? 'text-ink' : 'text-ink-faint')}>{file?.name ?? t('vat.upload.file')}</span>
    </div>
  )
}

/** Downloads an export.Report endpoint as Excel, CSV or PDF in the UI language. */
export function ReportDownloads({ path, query, label, fileName }: { path: string; query: Record<string, string | undefined>; label: MessageKey; fileName: string }) {
  const t = useT()
  const { locale } = useLocale()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const run = async (format: 'xlsx' | 'csv' | 'pdf') => {
    setBusy(true)
    try {
      await downloadReport(path, { ...query, lang: locale }, format, fileName)
    } catch (e) {
      toast.show({ tone: 'error', title: t('reports.downloadFailed'), description: errorMessage(e, t) })
    } finally {
      setBusy(false)
    }
  }
  return (
    <Menu as="div" className="relative">
      <MenuButton className={buttonClasses({ variant: 'secondary', size: 'sm' })} disabled={busy}>
        {t(label)}
      </MenuButton>
      <MenuItems anchor="bottom end" className="z-50 min-w-36 rounded-[10px] border border-border bg-surface p-1.5 font-sans shadow-[var(--shadow-pop)] outline-none [--anchor-gap:4px]">
        {(['xlsx', 'pdf', 'csv'] as const).map((f) => (
          <MenuItem key={f}>
            <button type="button" onClick={() => void run(f)} className="flex w-full rounded-[6px] px-2.5 py-2 text-left text-[13px] text-ink data-[focus]:bg-raised">
              {t(`reports.download.${f}`)}
            </button>
          </MenuItem>
        ))}
      </MenuItems>
    </Menu>
  )
}

const FLOW_STEPS = [1, 2, 3, 4] as const

/** The four-step Coretax workflow, shown on the VAT screens. */
export function VatFlow({ compact = false }: { compact?: boolean }) {
  const t = useT()
  const [open, setOpen] = useState(!compact)
  if (compact && !open)
    return (
      <button type="button" onClick={() => setOpen(true)} className="self-start text-[13px] text-ink-dim underline-offset-2 hover:text-ink hover:underline">
        {t('vat.flow.toggle')}
      </button>
    )
  return (
    <section className="flex flex-col gap-3 rounded-[10px] border border-border bg-canvas/40 px-5 py-4">
      <div className="flex items-center justify-between">
        <p className="text-[12px] font-medium tracking-[0.06em] text-ink-faint uppercase">{t('vat.flow.title')}</p>
        {compact && (
          <button type="button" onClick={() => setOpen(false)} className="text-[12px] text-ink-faint hover:text-ink">
            {t('common.close')}
          </button>
        )}
      </div>
      <ol className="grid grid-cols-2 gap-x-6 gap-y-4 xl:grid-cols-4">
        {FLOW_STEPS.map((n) => (
          <li key={n} className="flex gap-3">
            <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-ink font-mono text-[12px] text-surface">{n}</span>
            <div className="flex flex-col gap-0.5">
              <p className="text-[14px] font-medium text-ink">{t(`vat.flow.${n}.title`)}</p>
              <p className="text-[13px] leading-[18px] text-ink-dim">{t(`vat.flow.${n}.body`)}</p>
            </div>
          </li>
        ))}
      </ol>
    </section>
  )
}

/** Status badge of a VAT period. */
export function VatStatusBadge({ status, reopened }: { status: 'open' | 'reported'; reopened?: boolean }) {
  const t = useT()
  if (status === 'reported') return <Badge tone="positive">{t('vat.status.reported')}</Badge>
  if (reopened) return <Badge tone="warning">{t('vat.status.reopened')}</Badge>
  return <Badge tone="neutral">{t('vat.status.open')}</Badge>
}
