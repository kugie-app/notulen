import { useRef, useState, type ReactNode } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { createFileRoute } from '@tanstack/react-router'
import { formatDate, hasKey, useLocale, useT } from '@notulen/i18n'
import { Badge, Button, cx, DateInput, formatIDR, MoneyInput, NotulenMark, PageSpinner, Textarea, TextField, toCents } from '@notulen/ui'
import { saveBlob } from '../../lib/download'
import { API_URL } from '../../lib/env'
import { formatQty } from '../../lib/qty'
import { today } from '../../lib/dates'
import { PublicError, publicLineAmount, publicStatus, type PublicInvoice } from '../../lib/publicInvoice'

// The page a customer opens from an invoice email (Paper "Pembayaran" F2/F3).
// No session and no app shell: it talks to /api/v1/public with plain fetch.

export const Route = createFileRoute('/i/$token')({ component: PublicInvoicePage })

const base = (token: string) => `${API_URL}/api/v1/public/invoices/${encodeURIComponent(token)}`

async function fetchJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, { credentials: 'omit', ...init })
  if (!res.ok) {
    let code = 'internal'
    let fields: Record<string, string> = {}
    try {
      const body = (await res.json()) as { error?: { code?: string; fields?: Record<string, string> } }
      code = body.error?.code ?? code
      fields = body.error?.fields ?? {}
    } catch {
      /* not JSON */
    }
    throw new PublicError(res.status, code, fields)
  }
  return (await res.json()) as T
}

function PublicInvoicePage() {
  const { token } = Route.useParams()
  const t = useT()
  const q = useQuery({
    queryKey: ['public-invoice', token],
    queryFn: ({ signal }) => fetchJSON<PublicInvoice>(base(token), { signal }),
    retry: (n, e) => !(e instanceof PublicError && e.status < 500) && n < 2,
    refetchOnWindowFocus: false,
  })
  const [claimed, setClaimed] = useState(false)
  const [form, setForm] = useState(false)

  if (q.isPending) return <PageSpinner />
  if (q.error) {
    const e = q.error
    if (e instanceof PublicError && e.status === 410) return <Shell><Message title={t('public.paidTitle')} body={t('public.paidBody')} tone="paid" /></Shell>
    if (e instanceof PublicError && e.status === 404) return <Shell><Message title={t('public.notFoundTitle')} body={t('public.notFoundBody')} /></Shell>
    if (e instanceof PublicError && e.status === 429) return <Shell><Message title={t('public.rateTitle')} body={t('public.rateBody')} /></Shell>
    return <Shell><Message title={t('public.errorTitle')} body={t('public.errorBody')} /></Shell>
  }
  const data = q.data
  const status = publicStatus(data, claimed)
  return (
    <Shell poweredBy={data.powered_by}>
      <div className="flex flex-wrap items-start justify-center gap-6">
        <InvoiceCard token={token} data={data} status={status} />
        {status === 'paid' ? (
          <SideCard>
            <Message title={t('public.paidTitle')} body={t('public.paidBody')} tone="paid" bare />
          </SideCard>
        ) : status === 'claimed' ? (
          <SideCard>
            <Sent data={data} />
          </SideCard>
        ) : form ? (
          <SideCard>
            <ClaimForm token={token} data={data} onDone={() => setClaimed(true)} onCancel={() => setForm(false)} />
          </SideCard>
        ) : (
          <SideCard>
            <HowToPay data={data} onPaid={() => setForm(true)} />
          </SideCard>
        )}
      </div>
    </Shell>
  )
}

function Shell({ children, poweredBy = true }: { children: ReactNode; poweredBy?: boolean }) {
  const t = useT()
  return (
    <div className="flex min-h-screen flex-col items-center bg-canvas px-4 py-10 font-sans">
      <div className="w-full max-w-[924px] flex-1">{children}</div>
      {poweredBy && (
        <a href="https://notulen.id" className="mt-10 flex items-center gap-1.5 text-[12px] text-ink-faint hover:text-ink-dim">
          <NotulenMark size={12} color="currentColor" />
          {t('public.poweredBy')}
        </a>
      )}
    </div>
  )
}

function SideCard({ children }: { children: ReactNode }) {
  return <section className="flex w-[380px] max-w-full flex-col gap-4 rounded-[16px] border border-border bg-surface p-6">{children}</section>
}

function Message({ title, body, tone, bare }: { title: string; body: string; tone?: 'paid'; bare?: boolean }) {
  const inner = (
    <div className="flex flex-col items-center gap-3 text-center">
      {tone === 'paid' && <Tick />}
      <p className="text-[18px] font-medium text-ink">{title}</p>
      <p className="max-w-[360px] text-[13px] leading-5 text-ink-dim">{body}</p>
    </div>
  )
  if (bare) return inner
  return <div className="mx-auto mt-[12vh] w-[440px] max-w-full rounded-[16px] border border-border bg-surface p-8">{inner}</div>
}

function Tick() {
  return (
    <span className="flex size-10 items-center justify-center rounded-[10px] border border-ink bg-highlight">
      <svg width="18" height="18" viewBox="0 0 16 16" fill="none" aria-hidden>
        <path d="M3.5 8.4l2.9 2.9 6.1-6.6" stroke="#0C0A08" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    </span>
  )
}

function InvoiceCard({ token, data, status }: { token: string; data: PublicInvoice; status: 'open' | 'claimed' | 'paid' }) {
  const t = useT()
  const { locale } = useLocale()
  const inv = data.invoice
  const b = data.business
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState(false)
  const nz = (v: string) => (toCents(v) ?? 0n) !== 0n
  const download = () => {
    setBusy(true)
    setErr(false)
    fetch(`${base(token)}/pdf`, { credentials: 'omit' })
      .then(async (r) => {
        if (!r.ok) throw new Error(String(r.status))
        saveBlob(await r.blob(), `${inv.number.replace(/[^\w.-]+/g, '_')}.pdf`)
      })
      .catch(() => setErr(true))
      .finally(() => setBusy(false))
  }
  const amount = nz(inv.paid_amount) ? inv.balance : inv.total
  return (
    <section className="flex w-[520px] max-w-full flex-col gap-5 rounded-[16px] border border-border bg-surface p-7">
      <div className="flex items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2.5">
          {b.logo_url ? (
            <img src={b.logo_url} alt="" className="size-8 rounded-[8px] object-contain" />
          ) : (
            <span className="flex size-8 items-center justify-center rounded-[8px] bg-ink text-[13px] font-semibold text-surface">{b.name.slice(0, 1).toUpperCase()}</span>
          )}
          <p className="truncate text-[14px] font-medium text-ink">{b.name}</p>
        </div>
        {status === 'paid' ? (
          <Badge status="paid" label={t('public.badge.paid')} />
        ) : status === 'claimed' ? (
          <Badge status="claimed" label={t('public.badge.claimed')} />
        ) : inv.status === 'overdue' ? (
          <Badge status="overdue" label={t('public.badge.overdue')} />
        ) : (
          <Badge status="sent" label={t('public.badge.unpaid')} />
        )}
      </div>
      <div className="flex flex-col gap-1">
        <p className="text-[13px] text-ink-dim">{t('public.invoiceFor', { number: inv.number, customer: inv.customer_name })}</p>
        <p className="text-[40px] leading-[1.1] font-medium tracking-[-0.03em] text-ink">{formatIDR(amount)}</p>
        <p className="text-[13px] text-ink-dim">
          {t('public.dates', { due: formatDate(inv.due_date, locale, 'long'), date: formatDate(inv.date, locale, 'long') })}
        </p>
      </div>
      <div className="flex flex-col">
        {inv.lines.map((l, i) => (
          <div key={i} className="flex items-baseline justify-between gap-4 border-b border-border py-2.5">
            <div className="flex min-w-0 flex-col gap-0.5">
              <p className="text-[13px] text-ink">{l.description}</p>
              <p className="font-mono text-[12px] text-ink-faint">
                {formatQty(l.qty, locale)}
                {l.unit ? ` ${l.unit}` : ''} × {formatIDR(l.unit_price, { symbol: false })}
              </p>
            </div>
            <p className="shrink-0 font-mono text-[12px] text-ink">{formatIDR(publicLineAmount(l, inv.prices_include_tax), { symbol: false })}</p>
          </div>
        ))}
        <div className="flex flex-col gap-1.5 pt-3">
          <Line label={t('sales.totals.subtotal')} value={inv.subtotal} />
          {nz(inv.discount) && <Line label={t('sales.totals.discount')} value={`-${inv.discount}`} />}
          {inv.transaction_code === '04' && nz(inv.other_dpp) && <Line label={t('sales.totals.otherDpp')} value={inv.other_dpp} />}
          <Line label={t('sales.totals.ppn')} value={inv.ppn} />
          {nz(inv.ppnbm) && <Line label={t('sales.totals.ppnbm')} value={inv.ppnbm} />}
          <Line label={t('sales.totals.total')} value={inv.total} strong />
          {nz(inv.paid_amount) && <Line label={t('sales.totals.paid')} value={`-${inv.paid_amount}`} />}
          {nz(inv.paid_amount) && <Line label={t('sales.totals.balance')} value={inv.balance} strong />}
        </div>
      </div>
      {(inv.notes || inv.terms) && <p className="text-[12px] leading-5 whitespace-pre-line text-ink-dim">{[inv.notes, inv.terms].filter(Boolean).join('\n\n')}</p>}
      <div className="flex items-center gap-2">
        <Button size="sm" variant="secondary" label={t('sales.downloadPdf')} loading={busy} onClick={download} />
        {err && <span className="text-[12px] text-negative">{t('public.pdfFailed')}</span>}
      </div>
      <p className="text-[11px] leading-4 text-ink-faint">
        {[b.legal_name || b.name, [b.address, b.city].filter(Boolean).join(', '), b.npwp && `NPWP ${b.npwp}`, b.email, b.phone].filter(Boolean).join(' · ')}
      </p>
    </section>
  )
}

function Line({ label, value, strong }: { label: string; value: string; strong?: boolean }) {
  return (
    <div className="flex items-baseline justify-between gap-4">
      <p className={cx('text-[12px]', strong ? 'font-medium text-ink' : 'text-ink-dim')}>{label}</p>
      <p className={cx('font-mono text-[12px]', strong ? 'font-medium text-ink' : 'text-ink')}>{formatIDR(value)}</p>
    </div>
  )
}

function Copy({ value }: { value: string }) {
  const t = useT()
  const [done, setDone] = useState(false)
  return (
    <button
      type="button"
      className="shrink-0 text-[12px] text-ink underline underline-offset-2"
      onClick={() =>
        void navigator.clipboard.writeText(value).then(() => {
          setDone(true)
          setTimeout(() => setDone(false), 1500)
        })
      }
    >
      {done ? t('public.copied') : t('public.copy')}
    </button>
  )
}

function PayRow({ label, value, copy }: { label: string; value: ReactNode; copy?: string }) {
  return (
    <div className="flex items-center gap-3 border-b border-border px-3.5 py-2.5 last:border-b-0">
      <p className="w-[110px] shrink-0 text-[12px] text-ink-dim">{label}</p>
      <p className="min-w-0 flex-1 text-[13px] text-ink [overflow-wrap:anywhere]">{value}</p>
      {copy && <Copy value={copy} />}
    </div>
  )
}

function HowToPay({ data, onPaid }: { data: PublicInvoice; onPaid: () => void }) {
  const t = useT()
  const banks = data.payment.bank_accounts ?? []
  const amount = data.invoice.balance
  const rupiah = (toCents(amount) ?? 0n) / 100n
  return (
    <>
      <div className="flex flex-col gap-1">
        <p className="text-[16px] font-medium text-ink">{t('public.howTitle')}</p>
        <p className="text-[13px] leading-5 text-ink-dim">{t('public.howBody')}</p>
      </div>
      {banks.length === 0 ? (
        <p className="rounded-[8px] bg-canvas px-3.5 py-3 text-[13px] text-ink-dim">{data.payment.note || t('public.noBank', { business: data.business.name })}</p>
      ) : (
        banks.map((a, i) => (
          <div key={i} className="flex flex-col rounded-[8px] bg-canvas">
            <PayRow label={t('public.bank')} value={a.bank_name} />
            <PayRow label={t('public.accountNumber')} value={<span className="font-mono">{a.account_number}</span>} copy={a.account_number.replace(/\s+/g, '')} />
            <PayRow label={t('public.accountHolder')} value={a.account_holder} />
            {i === 0 && (
              <>
                <PayRow label={t('public.amount')} value={<span className="font-mono">{formatIDR(amount)}</span>} copy={rupiah.toString()} />
                <PayRow label={t('public.reference')} value={<span className="font-mono">{data.invoice.number}</span>} copy={data.invoice.number} />
              </>
            )}
          </div>
        ))
      )}
      {banks.length > 0 && data.payment.note && <p className="text-[12px] leading-4 text-ink-dim">{data.payment.note}</p>}
      <Button className="w-full shadow-[#FFFFFF_0_0_0_3px,#0C0A08_0_0_0_5px]" label={t('public.iPaid')} onClick={onPaid} />
      <p className="text-[12px] leading-4 text-ink-faint">{t('public.iPaidNote', { business: data.business.name })}</p>
    </>
  )
}

const MAX_PROOF = 5 * 1024 * 1024
const PROOF_TYPES = ['image/jpeg', 'image/png', 'image/webp', 'application/pdf']

function ClaimForm({ token, data, onDone, onCancel }: { token: string; data: PublicInvoice; onDone: () => void; onCancel: () => void }) {
  const t = useT()
  const [name, setName] = useState(data.invoice.customer_name)
  const [amount, setAmount] = useState(data.invoice.balance)
  const [date, setDate] = useState(today())
  const [note, setNote] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [fileErr, setFileErr] = useState<string | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const send = useMutation({
    mutationFn: () => {
      const fd = new FormData()
      fd.append('payer_name', name)
      fd.append('amount', amount || '0')
      fd.append('date', date)
      fd.append('note', note)
      if (file) fd.append('proof', file)
      return fetchJSON<{ id: string; status: string }>(`${base(token)}/claim-paid`, { method: 'POST', body: fd })
    },
    onSuccess: onDone,
  })
  const e = send.error instanceof PublicError ? send.error : null
  const fe = (f: string) => {
    const code = e?.fields[f]
    if (!code) return undefined
    const key = `public.err.${code}`
    return hasKey(key) ? t(key) : t('public.err.invalid')
  }
  const general = e && Object.keys(e.fields).length === 0 ? (e.code === 'claim_pending' ? t('public.err.claim_pending') : e.status === 429 ? t('public.rateBody') : t('public.errorBody')) : send.error && !e ? t('public.errorBody') : null
  const pick = (f: File | undefined) => {
    setFileErr(null)
    if (!f) return setFile(null)
    if (f.size > MAX_PROOF) return setFileErr(t('public.err.too_large'))
    if (!PROOF_TYPES.includes(f.type)) return setFileErr(t('public.err.invalid_type'))
    setFile(f)
  }
  return (
    <>
      <div className="flex flex-col gap-1">
        <p className="text-[16px] font-medium text-ink">{t('public.confirmTitle')}</p>
        <p className="text-[13px] leading-5 text-ink-dim">{t('public.confirmBody', { business: data.business.name })}</p>
      </div>
      <TextField label={t('public.payerName')} value={name} onChange={(ev) => setName(ev.target.value)} error={fe('payer_name')} />
      <DateInput label={t('public.transferDate')} value={date} max={today()} onChange={setDate} error={fe('date')} />
      <MoneyInput label={t('public.amount')} value={amount} onChange={setAmount} error={fe('amount')} />
      <Textarea label={t('public.note')} value={note} rows={2} placeholder={t('public.notePlaceholder')} onChange={(ev) => setNote(ev.target.value)} error={fe('note')} />
      <div className="flex flex-col gap-1.5">
        <p className="text-[13px] font-medium text-ink">
          {t('public.proof')} <span className="font-normal text-ink-faint">{t('public.optional')}</span>
        </p>
        <input ref={input} type="file" accept={PROOF_TYPES.join(',')} className="hidden" onChange={(ev) => pick(ev.target.files?.[0])} />
        <button
          type="button"
          onClick={() => input.current?.click()}
          className="flex h-16 items-center justify-center rounded-[8px] border border-dashed border-border-strong text-[13px] text-ink-dim hover:border-ink hover:text-ink"
        >
          {file ? file.name : t('public.proofPick')}
        </button>
        {(fileErr ?? fe('proof')) && <p className="text-[12px] text-negative">{fileErr ?? fe('proof')}</p>}
      </div>
      {general && <p className="text-[12px] text-negative">{general}</p>}
      <div className="flex flex-col gap-2">
        <Button className="w-full" label={t('public.send')} loading={send.isPending} onClick={() => send.mutate()} />
        <Button className="w-full" variant="ghost" label={t('public.back')} onClick={onCancel} />
      </div>
      <p className="text-[12px] leading-4 text-ink-faint">{t('public.sendNote')}</p>
    </>
  )
}

function Sent({ data }: { data: PublicInvoice }) {
  const t = useT()
  return (
    <div className="flex flex-col gap-4">
      <Tick />
      <div className="flex flex-col gap-1">
        <p className="text-[16px] font-medium text-ink">{t('public.sentTitle')}</p>
        <p className="text-[13px] leading-5 text-ink-dim">{t('public.sentBody', { business: data.business.name })}</p>
      </div>
      <div className="flex flex-col gap-2 rounded-[8px] bg-canvas px-3.5 py-3">
        <Step done label={t('public.step.sent')} />
        <Step done label={t('public.step.claimed')} />
        <Step label={t('public.step.checking', { business: data.business.name })} />
        <Step label={t('public.step.paid')} />
      </div>
    </div>
  )
}

function Step({ label, done }: { label: string; done?: boolean }) {
  return (
    <div className="flex items-center gap-2.5 text-[13px]">
      {done ? (
        <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden>
          <path d="M2.5 6.2l2.3 2.3 4.7-5" stroke="var(--color-positive)" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      ) : (
        <span className="size-3 rounded-full border border-ink-faint" />
      )}
      <span className={done ? 'text-ink' : 'text-ink-dim'}>{label}</span>
    </div>
  )
}
