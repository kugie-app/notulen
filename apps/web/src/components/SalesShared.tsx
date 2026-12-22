import { useMemo, useRef, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { hasKey, useLocale, useT, type TFunction } from '@notulen/i18n'
import {
  Badge,
  Button,
  Card,
  Combobox,
  cx,
  DateRangePicker,
  defaultPresets,
  Dialog,
  EmptyState,
  SearchField,
  Spinner,
  Textarea,
  type DateRange,
  type SelectOption,
} from '@notulen/ui'
import { api, ApiError, biz } from '../lib/api'
import { useContactOptions } from '../lib/contacts'
import { saveBlob } from '../lib/download'
import { API_URL } from '../lib/env'
import { errorMessage } from '../lib/errors'
import { useAccountOptions } from '../lib/ledger'
import { useSave } from '../lib/mutation'
import { invoiceBadge, docTone, salesKeys, useAttachments, type Attachment } from '../lib/sales'
import type { AccountRow } from '../lib/types'

/** Translates a server status or state ("partially_delivered") with a fallback to the raw value. */
export function statusLabel(t: TFunction, status: string): string {
  const key = `sales.status.${status}`
  return hasKey(key) ? t(key) : status
}

export function InvoiceStatusBadge({ status }: { status: string }) {
  const t = useT()
  const b = invoiceBadge(status)
  return <Badge status={b.status} tone={b.tone} label={statusLabel(t, status)} />
}

export function DocStatusBadge({ status }: { status: string }) {
  const t = useT()
  return <Badge tone={docTone(status)} label={statusLabel(t, status)} />
}

/** Active customers for pickers. */
export function useCustomerOptions(businessId: string) {
  return useContactOptions(businessId, 'customer')
}

const cashOnly = (a: AccountRow) => a.category === 'cash_bank'

/** Cash and bank accounts for "received into" pickers. */
export function useBankOptions(businessId: string): { options: SelectOption[]; byId: Map<string, AccountRow> } {
  return useAccountOptions(businessId, cashOnly)
}

const ALL: DateRange = { from: '2000-01-01', to: '2099-12-31' }

export interface ListFilterValue {
  q: string
  contact_id?: string
  from?: string
  to?: string
}

/** Search, customer and date filters above a sales list. Dates default to "all". */
export function SalesListFilters({ businessId, value, onChange, placeholder, extra }: { businessId: string; value: ListFilterValue; onChange: (v: ListFilterValue) => void; placeholder?: string; extra?: ReactNode }) {
  const t = useT()
  const customers = useCustomerOptions(businessId)
  const presets = useMemo(() => [{ key: 'all', label: t('sales.filter.allDates'), range: ALL }, ...defaultPresets(t)], [t])
  const range = value.from && value.to ? { from: value.from, to: value.to } : ALL
  return (
    <div className="flex flex-wrap items-center gap-3">
      <SearchField
        shortcut=""
        className="w-[300px] max-w-full border-border-strong bg-surface"
        placeholder={placeholder ?? t('sales.filter.search')}
        value={value.q}
        onChange={(e) => onChange({ ...value, q: e.target.value })}
      />
      <div className="flex-1" />
      {extra}
      <Combobox
        className="w-[220px]"
        value={value.contact_id ?? null}
        onChange={(v) => onChange({ ...value, contact_id: v || undefined })}
        options={[{ value: '', label: t('sales.filter.allCustomers') }, ...customers.options]}
        placeholder={t('sales.filter.customer')}
      />
      <DateRangePicker
        value={range}
        presets={presets}
        onChange={(r) => onChange({ ...value, ...(r.from === ALL.from && r.to === ALL.to ? { from: undefined, to: undefined } : r) })}
      />
    </div>
  )
}

/** validateSearch for list screens: ?q=&contact_id=&from=&to= */
export function listSearch(s: Record<string, unknown>): Partial<ListFilterValue> {
  const iso = /^\d{4}-\d{2}-\d{2}$/
  const str = (v: unknown) => (typeof v === 'string' && v !== '' ? v : undefined)
  return {
    q: str(s.q),
    contact_id: str(s.contact_id),
    from: typeof s.from === 'string' && iso.test(s.from) ? s.from : undefined,
    to: typeof s.to === 'string' && iso.test(s.to) ? s.to : undefined,
  }
}

/** Search params without empty values, so URLs stay short. */
export function cleanSearch<T extends Record<string, unknown>>(v: T): Partial<T> {
  const out: Partial<T> = {}
  for (const [k, x] of Object.entries(v)) if (x !== undefined && x !== '' && x !== null) (out as Record<string, unknown>)[k] = x
  return out
}

/** A headline figure (Paper S1: "Belum dibayar Rp 64.750.000"). */
export function HeadFigure({ label, children, tone }: { label: ReactNode; children: ReactNode; tone?: 'negative' }) {
  return (
    <div className="flex flex-col gap-1">
      <p className="text-[14px] text-ink-dim">{label}</p>
      <p className={cx('text-[22px] font-medium tracking-[-0.02em] whitespace-nowrap', tone === 'negative' ? 'text-negative' : 'text-ink')}>{children}</p>
    </div>
  )
}

export function InfoRow({ label, children, mono }: { label: ReactNode; children: ReactNode; mono?: boolean }) {
  return (
    <div className="flex items-baseline justify-between gap-4 py-1.5 text-[13px]">
      <p className="shrink-0 text-ink-dim">{label}</p>
      <div className={cx('min-w-0 text-right text-ink [overflow-wrap:anywhere]', mono && 'font-mono')}>{children || <span className="text-ink-faint">–</span>}</div>
    </div>
  )
}

/** Box around a list: spinner, error, empty, or the table. */
export function ListShell({ pending, error, empty, emptyTitle, emptyBody, action, children }: { pending: boolean; error: unknown; empty: boolean; emptyTitle: ReactNode; emptyBody?: ReactNode; action?: ReactNode; children: ReactNode }) {
  const t = useT()
  return (
    <div className="overflow-x-auto rounded-[10px] border border-border bg-surface">
      {pending ? (
        <div className="flex justify-center py-12">
          <Spinner />
        </div>
      ) : error ? (
        <EmptyState title={t('error.title')} description={errorMessage(error, t)} />
      ) : empty ? (
        <EmptyState title={emptyTitle} description={emptyBody} action={action} />
      ) : (
        children
      )}
    </div>
  )
}

/** A dialog that asks before something irreversible (void, delete). */
export function ConfirmDialog({
  open,
  onClose,
  title,
  body,
  confirm,
  onConfirm,
  pending,
  danger = true,
  reason,
}: {
  open: boolean
  onClose: () => void
  title: ReactNode
  body?: ReactNode
  confirm: ReactNode
  onConfirm: (reason: string) => void
  pending?: boolean
  danger?: boolean
  /** Shows a reason field (rejecting a claim) */
  reason?: ReactNode
}) {
  const t = useT()
  const [text, setText] = useState('')
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={title}
      description={body}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button variant={danger ? 'danger' : 'primary'} label={confirm} loading={pending} onClick={() => onConfirm(text)} />
        </>
      }
    >
      {reason && <Textarea label={reason} value={text} onChange={(e) => setText(e.target.value)} rows={2} />}
    </Dialog>
  )
}

/** Downloads a PDF (or any file) from an API path with the session cookie. */
export async function downloadFile(path: string, fallbackName: string): Promise<void> {
  const res = await fetch(`${API_URL}/api/v1${path}`, { credentials: 'include' })
  if (!res.ok) {
    let code = 'internal'
    try {
      code = ((await res.json()) as { error?: { code?: string } }).error?.code ?? code
    } catch {
      /* not JSON */
    }
    throw new ApiError(res.status, code, res.statusText)
  }
  saveBlob(await res.blob(), fallbackName)
}

/** A "Unduh PDF" button for a document path; shows a failure inline. */
export function PdfButton({ businessId, path, name, variant = 'secondary' }: { businessId: string; path: string; name: string; variant?: 'secondary' | 'ghost' }) {
  const t = useT()
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<string | null>(null)
  return (
    <span className="flex items-center gap-2">
      <Button
        size="sm"
        variant={variant}
        label={t('sales.downloadPdf')}
        loading={busy}
        onClick={() => {
          setBusy(true)
          setErr(null)
          downloadFile(biz(businessId, path), `${name.replace(/[^\w.-]+/g, '_')}.pdf`)
            .catch((e: unknown) => setErr(errorMessage(e, t)))
            .finally(() => setBusy(false))
        }}
      />
      {err && <span className="text-[12px] text-negative">{err}</span>}
    </span>
  )
}

function fileSize(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

/** Files attached to a document (generic /attachments with entity + entity_id). */
export function AttachmentsCard({ businessId, entity, entityId, canEdit }: { businessId: string; entity: string; entityId: string; canEdit: boolean }) {
  const t = useT()
  const list = useAttachments(businessId, entity, entityId)
  const input = useRef<HTMLInputElement>(null)
  const upload = useSave({
    mutationFn: (file: File, ctx) => {
      const fd = new FormData()
      fd.append('file', file)
      fd.append('entity', entity)
      fd.append('entity_id', entityId)
      return api.post<Attachment>(biz(businessId, '/attachments'), fd, ctx)
    },
    invalidate: () => [salesKeys.attachments(businessId, entity, entityId)],
    success: 'sales.attachments.uploaded',
  })
  const remove = useSave({
    mutationFn: (id: string) => api.delete(biz(businessId, `/attachments/${id}`)),
    invalidate: () => [salesKeys.attachments(businessId, entity, entityId)],
  })
  const open = (id: string) =>
    void api.get<{ url: string }>(biz(businessId, `/attachments/${id}/download`)).then((r) => window.open(r.url, '_blank', 'noopener'))
  const rows = list.data ?? []
  return (
    <Card
      title={t('sales.attachments')}
      meta={
        canEdit && (
          <>
            <input
              ref={input}
              type="file"
              className="hidden"
              onChange={(e) => {
                const f = e.target.files?.[0]
                if (f) upload.mutate(f)
                e.target.value = ''
              }}
            />
            <Button size="sm" variant="ghost" label={t('sales.attachments.add')} loading={upload.isPending} onClick={() => input.current?.click()} />
          </>
        )
      }
    >
      {list.isPending ? (
        <div className="flex justify-center py-4">
          <Spinner />
        </div>
      ) : rows.length === 0 ? (
        <p className="px-5 py-3 text-[13px] text-ink-faint">{t('sales.attachments.none')}</p>
      ) : (
        rows.map((a) => (
          <div key={a.id} className="flex items-center gap-3 border-b border-border px-5 py-2.5 text-[13px] last:border-b-0">
            <button type="button" className="min-w-0 flex-1 truncate text-left font-mono text-ink hover:underline" onClick={() => open(a.id)}>
              {a.file_name}
            </button>
            <span className="text-[12px] text-ink-faint">{fileSize(a.size_bytes)}</span>
            {canEdit && (
              <button type="button" className="text-[12px] text-ink-dim hover:text-negative" onClick={() => remove.mutate(a.id)}>
                {t('common.delete')}
              </button>
            )}
          </div>
        ))
      )}
    </Card>
  )
}

/** One step of a document history (Paper F4 "Riwayat"). */
export function TimelineItem({ done, failed, title, detail, to }: { done: boolean; failed?: boolean; title: ReactNode; detail?: ReactNode; to?: ReactNode }) {
  return (
    <div className="flex gap-2.5 py-1.5">
      <span className="mt-[3px] flex size-3.5 shrink-0 items-center justify-center">
        {done ? (
          <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden>
            <path d="M2.5 6.2l2.3 2.3 4.7-5" stroke="var(--color-positive)" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
        ) : (
          <span className={failed ? 'size-2.5 rounded-full bg-negative' : 'size-2.5 rounded-full border border-ink-faint'} />
        )}
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="text-[13px] text-ink">{title}</p>
        {detail && <p className={`text-[12px] break-words ${failed ? 'text-negative' : 'text-ink-faint'}`}>{detail}</p>}
      </div>
      {to}
    </div>
  )
}

/** Link-styled text inside tables. */
export function DocLink({ children, ...props }: { children: ReactNode } & React.ComponentProps<typeof Link>) {
  return (
    <Link {...props} className="font-mono text-[13px] text-ink hover:underline" onClick={(e) => e.stopPropagation()}>
      {children}
    </Link>
  )
}

/** Formats a number of days relative to today: "3 hari lagi" / "lewat 5 hari". */
export function useRelativeDays() {
  const t = useT()
  const { locale } = useLocale()
  return (days: number) => (days === 0 ? t('sales.days.today') : days > 0 ? t('sales.days.in', { n: days.toLocaleString(locale) }) : t('sales.days.ago', { n: (-days).toLocaleString(locale) }))
}

/** Opens a claim's transfer proof (a short-lived signed URL). */
export function ProofLink({ businessId, claimId }: { businessId: string; claimId: string }) {
  const t = useT()
  const [err, setErr] = useState<string | null>(null)
  return (
    <span className="flex items-center gap-2">
      <button
        type="button"
        className="self-start text-[13px] text-ink underline underline-offset-2"
        onClick={() =>
          void api
            .get<{ url: string }>(biz(businessId, `/sales/payment-claims/${claimId}/proof`))
            .then((r) => window.open(r.url, '_blank', 'noopener'))
            .catch((e: unknown) => setErr(errorMessage(e, t)))
        }
      >
        {t('sales.claim.viewProof')}
      </button>
      {err && <span className="text-[12px] text-negative">{err}</span>}
    </span>
  )
}
