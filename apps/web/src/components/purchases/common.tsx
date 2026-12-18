import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { useLocale, useT, type MessageKey } from '@notulen/i18n'
import { Badge, Breadcrumb, Button, Combobox, ContactOption, Dialog, useToast, type SelectOption } from '@notulen/ui'
import { api, biz, type Query } from '../../lib/api'
import { contactKind, taxIdLine, useContactOptions } from '../../lib/contacts'
import { downloadReport } from '../../lib/download'
import { errorMessage } from '../../lib/errors'
import { useAccountOptions } from '../../lib/ledger'
import { useSave } from '../../lib/mutation'
import { purKeys, statusView } from '../../lib/purchases'
import type { CalcRequest, CalcResult } from '../../lib/tax'
import { Notice } from '../AuthLayout'

/** "Pembelian / <section> / <doc>" breadcrumb for the top bar. */
export function PurchasesCrumb({ items }: { items: ReactNode[] }) {
  const t = useT()
  return <Breadcrumb items={[t('nav.section.purchases'), ...items]} />
}

/** A crumb that links back to a list. */
export function CrumbLink({ to, businessId, label }: { to: '/b/$businessId/purchases/orders' | '/b/$businessId/purchases/receipts' | '/b/$businessId/purchases/bills' | '/b/$businessId/purchases/payments' | '/b/$businessId/purchases/deposits' | '/b/$businessId/purchases/returns' | '/b/$businessId/purchases/exchanges'; businessId: string; label: string }) {
  return (
    <Link to={to} params={{ businessId }} className="hover:text-ink">
      {label}
    </Link>
  )
}

/** Status badge for any purchase document. */
export function StatusBadge({ status, overdue }: { status: string; overdue?: boolean }) {
  const t = useT()
  const v = statusView(status, { overdue })
  return <Badge tone={v.tone}>{t(`purchases.status.${v.key}` as MessageKey)}</Badge>
}

/** Label/value pairs under a document heading. */
export function Facts({ items }: { items: Array<[string, ReactNode]> }) {
  return (
    <dl className="flex flex-wrap gap-x-10 gap-y-3">
      {items.map(([k, v]) => (
        <div key={k} className="flex flex-col gap-0.5">
          <dt className="text-[12px] text-ink-faint">{k}</dt>
          <dd className="text-[14px] text-ink">{v}</dd>
        </div>
      ))}
    </dl>
  )
}

/** Supplier picker: suppliers only, each row as a Paper ContactOption. */
export function SupplierPicker({
  businessId,
  value,
  onChange,
  error,
  disabled,
  className,
  label,
}: {
  businessId: string
  value: string | null
  onChange: (v: string | null) => void
  error?: string
  disabled?: boolean
  className?: string
  label?: ReactNode
}) {
  const t = useT()
  const sup = useContactOptions(businessId, 'supplier')
  return (
    <Combobox
      className={className}
      label={label ?? t('purchases.f.supplier')}
      value={value}
      onChange={onChange}
      options={sup.options}
      placeholder={t('purchases.f.supplier.placeholder')}
      error={error}
      disabled={disabled}
      renderOption={(o, { focus }) => {
        const c = sup.byId.get(o.value)
        return <ContactOption name={o.label} type={c ? contactKind(c) : 'supplier'} taxId={c ? taxIdLine(c) : undefined} selected={focus} />
      }}
    />
  )
}

/** Cash, bank and credit card accounts for "paid from". */
export function usePayFromOptions(businessId: string): { options: SelectOption[] } {
  const filter = useMemo(() => (a: { category: string }) => a.category === 'cash_bank' || a.category === 'credit_card', [])
  const { options } = useAccountOptions(businessId, filter)
  return { options }
}

/** A value that follows input after it has been still for ms. */
export function useDebounced<T>(value: T, ms = 300): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const h = setTimeout(() => setV(value), ms)
    return () => clearTimeout(h)
  }, [value, ms])
  return v
}

/** Live totals from POST /tax/calculate (the same engine the server posts with). Nothing is saved. */
export function useTaxCalc(businessId: string, req: CalcRequest | null) {
  const body = useDebounced(req, 350)
  return useQuery({
    queryKey: ['biz', businessId, 'tax-calc', body] as const,
    queryFn: () => api.post<CalcResult>(biz(businessId, '/tax/calculate'), body),
    enabled: Boolean(body && body.lines.length > 0),
    placeholderData: (prev) => prev,
    retry: false,
    staleTime: 60_000,
  })
}

/** Confirm, then POST (or DELETE) an action on a document and refresh purchases data. */
export function ConfirmAction({
  businessId,
  label,
  title,
  body,
  path,
  method = 'post',
  payload,
  variant = 'secondary',
  confirmVariant = 'primary',
  success,
  onDone,
  children,
}: {
  businessId: string
  label: string
  title: string
  body?: string
  path: string
  method?: 'post' | 'delete'
  payload?: () => unknown
  variant?: 'primary' | 'secondary' | 'ghost' | 'danger'
  confirmVariant?: 'primary' | 'danger'
  success: MessageKey
  onDone?: () => void
  /** Extra fields inside the dialog (e.g. a date) */
  children?: ReactNode
}) {
  const t = useT()
  const [open, setOpen] = useState(false)
  const act = useSave({
    mutationFn: (_: void, ctx) => (method === 'delete' ? api.delete(biz(businessId, path)) : api.post(biz(businessId, path), payload?.() ?? {}, ctx)),
    invalidate: () => [purKeys.all(businessId), ['biz', businessId, 'ledger']],
    success,
    inlineFieldErrors: false,
    onSuccess: () => {
      setOpen(false)
      onDone?.()
    },
  })
  return (
    <>
      <Button variant={variant} size="sm" className={variant === 'ghost' && confirmVariant === 'danger' ? '!text-negative' : undefined} label={label} onClick={() => (act.reset(), setOpen(true))} />
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        size="sm"
        title={title}
        description={body}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setOpen(false)} />
            <Button variant={confirmVariant} label={label} loading={act.isPending} onClick={() => act.mutate()} />
          </>
        }
      >
        {children}
        {act.error ? <Notice tone="error">{errorMessage(act.error, t)}</Notice> : null}
      </Dialog>
    </>
  )
}

/** Downloads a server PDF (purchase order, payment voucher) in the UI language. */
export function PdfButton({ businessId, path, fileName, label }: { businessId: string; path: string; fileName: string; label?: string }) {
  const t = useT()
  const { locale } = useLocale()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const run = async () => {
    setBusy(true)
    try {
      const q: Query = { lang: locale }
      await downloadReport(biz(businessId, path), q, 'pdf', fileName.replace(/\//g, '-'))
    } catch (e) {
      toast.show({ tone: 'error', title: t('purchases.pdf.failed'), description: errorMessage(e, t) })
    } finally {
      setBusy(false)
    }
  }
  return <Button variant="secondary" size="sm" label={label ?? t('purchases.pdf')} loading={busy} onClick={() => void run()} />
}

/** Small heading over a group of fields in a form. */
export function FieldGroupTitle({ title, description }: { title: ReactNode; description?: ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5">
      <p className="text-[14px] leading-[18px] font-semibold text-ink">{title}</p>
      {description && <p className="text-[12px] text-ink-faint">{description}</p>}
    </div>
  )
}
