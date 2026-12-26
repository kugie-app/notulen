import { useQuery } from '@tanstack/react-query'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import {
  Amount,
  Button,
  Card,
  Checkbox,
  Combobox,
  DateInput,
  formatIDR,
  MoneyInput,
  SegmentedControl,
  Select,
  Spinner,
  TextField,
  TotalRow,
  toCents,
  useToast,
} from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { errorMessage } from '../../lib/errors'
import { calcRequest, linesSubtotal, PAYMENT_METHODS, usedLines, blankLine, type Attachment, type ExpenseForm, type LineForm } from '../../lib/expenses'
import { can } from '../../lib/grants'
import { useAccountOptions } from '../../lib/ledger'
import { useBusiness } from '../../lib/queries'
import { useReimbursementOptions } from '../../lib/reimbursements'
import { formatRate, isVAT, useTaxOptions, type CalcResult, type Tax } from '../../lib/tax'
import type { AccountRow } from '../../lib/types'
import { ContactPicker } from '../create/ContactPicker'
import { LINE, useNextLine } from '../../lib/keys'

const cashBank = (a: AccountRow) => a.category === 'cash_bank' || a.category === 'credit_card'
const vatTax = (t: Tax) => isVAT(t.kind) && !t.is_withholding && !t.is_archived
const pphTax = (t: Tax) => t.is_withholding && !t.is_archived

/** Value that settles after ms without changes (for the live tax preview). */
function useDebounced<T>(value: T, ms = 300): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const id = setTimeout(() => setV(value), ms)
    return () => clearTimeout(id)
  }, [value, ms])
  return v
}

/** Live totals from POST /tax/calculate for the form's lines. */
export function useExpenseCalc(businessId: string, form: ExpenseForm) {
  const req = useDebounced(useMemo(() => calcRequest(form), [form]))
  return useQuery({
    queryKey: ['biz', businessId, 'tax-calc', 'expense', req] as const,
    queryFn: () => api.post<CalcResult>(biz(businessId, '/tax/calculate'), req),
    enabled: req.lines.length > 0 && Boolean(req.date),
    placeholderData: (prev) => prev,
    retry: false,
  })
}

type Set = <K extends keyof ExpenseForm>(k: K, v: ExpenseForm[K]) => void

/** Header fields and lines of an expense (or a recurring template when template is set). */
export function ExpenseFields({
  businessId,
  form,
  set,
  errors,
  template = false,
  dateError,
}: {
  businessId: string
  form: ExpenseForm
  set: Set
  errors: Record<string, string>
  template?: boolean
  dateError?: string
}) {
  const t = useT()
  const cash = useAccountOptions(businessId, cashBank)
  const departments = useReimbursementOptions(businessId, can(useBusiness(businessId).data?.grants, 'reimbursements')).data?.departments ?? []
  return (
    <div className="flex flex-col gap-6">
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
        <ContactPicker businessId={businessId} kind="all"
          className="lg:col-span-2"
          label={t('expenses.f.payee')}
          value={form.contact_id}
          onChange={(v) => set('contact_id', v)}
          placeholder={t('expenses.f.payee.placeholder')}
          error={errors.contact_id}
        />
        {!template && <DateInput label={t('expenses.f.date')} value={form.date} onChange={(v) => set('date', v)} error={dateError ?? errors.date} required />}
      </div>
      <div className="flex flex-col gap-3">
        <SegmentedControl
          value={form.pay_later ? 'later' : 'now'}
          onChange={(v) => set('pay_later', v === 'later')}
          options={[
            { value: 'now', label: t('expenses.f.payNow') },
            { value: 'later', label: t('expenses.f.payLater') },
          ]}
        />
        {form.pay_later ? (
          template ? null : (
            <DateInput className="lg:w-[calc((100%-24px)/3)]" label={t('expenses.f.dueDate')} value={form.due_date} min={form.date} onChange={(v) => set('due_date', v)} helper={t('expenses.f.dueDate.help')} error={errors.due_date} />
          )
        ) : (
          <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
            <Combobox
              className="lg:col-span-2"
              label={t('expenses.f.payFrom')}
              value={form.pay_from_account_id}
              onChange={(v) => set('pay_from_account_id', v)}
              options={cash.options}
              placeholder={t('expenses.f.payFrom.placeholder')}
              error={errors.pay_from_account_id}
            />
            <Select
              label={t('expenses.f.method')}
              value={form.payment_method || null}
              onChange={(v) => set('payment_method', v)}
              options={PAYMENT_METHODS.map((m) => ({ value: m, label: t(`expenses.method.${m}`) }))}
              error={errors.payment_method}
            />
          </div>
        )}
      </div>
      <Card
        title={t('expenses.lines')}
        meta={<Checkbox checked={form.prices_include_tax} onChange={(v) => set('prices_include_tax', v)} label={t('expenses.f.pricesIncludeTax')} />}
        className="pb-3"
      >
        <ExpenseLines businessId={businessId} lines={form.lines} onChange={(l) => set('lines', l)} errors={errors} />
      </Card>
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
        <TextField fieldClassName={departments.length ? 'lg:col-span-2' : 'lg:col-span-3'} label={t('expenses.f.memo')} value={form.memo} onChange={(e) => set('memo', e.target.value)} error={errors.memo} />
        {departments.length > 0 && (
          <Select
            label={t('budgets.department')}
            helper={t('budgets.department.help')}
            value={form.department_id ?? ''}
            onChange={(v) => set('department_id', v || null)}
            options={[{ value: '', label: t('budgets.department.none') }, ...departments.map((d) => ({ value: d.id, label: d.name }))]}
            error={errors.department_id}
          />
        )}
      </div>
    </div>
  )
}

function ExpenseLines({ businessId, lines, onChange, errors }: { businessId: string; lines: LineForm[]; onChange: (l: LineForm[]) => void; errors: Record<string, string> }) {
  const t = useT()
  const { locale } = useLocale()
  const accounts = useAccountOptions(businessId)
  const vat = useTaxOptions(businessId, vatTax)
  const pph = useTaxOptions(businessId, pphTax)
  const vatOptions = [{ value: '', label: t('expenses.line.noTax') }, ...vat.options.map((o) => ({ ...o, hint: formatRate(vat.byId.get(o.value)?.rate ?? '0', locale) }))]
  const pphOptions = [{ value: '', label: t('expenses.line.noTax') }, ...pph.options.map((o) => ({ ...o, hint: formatRate(pph.byId.get(o.value)?.rate ?? '0', locale) }))]
  const patch = (i: number, p: Partial<LineForm>) => onChange(lines.map((l, j) => (j === i ? { ...l, ...p } : l)))
  // Index in the request body: only used lines are sent, so map errors back.
  const used = usedLines(lines)
  const errFor = (l: LineForm, f: string) => {
    const idx = used.indexOf(l)
    return idx >= 0 ? errors[`lines.${idx}.${f}`] : undefined
  }
  const add = () => onChange([...lines, blankLine()])
  const onKeyDown = useNextLine(lines.length, add)
  return (
    <div className="overflow-x-auto" onKeyDown={onKeyDown}>
      <div className="flex min-w-[860px] flex-col">
        <div className="grid grid-cols-[minmax(180px,1.3fr)_minmax(140px,1fr)_150px_130px_130px_28px] gap-2 px-5 pb-2 text-[12px] text-ink-faint">
          <span>{t('expenses.line.account')}</span>
          <span>{t('expenses.line.description')}</span>
          <span className="text-right">{t('expenses.line.amount')}</span>
          <span>{t('expenses.line.vat')}</span>
          <span>{t('expenses.line.pph')}</span>
          <span />
        </div>
        {lines.map((l, i) => (
          <div key={l.key} {...LINE} className="flex flex-col gap-1 border-t border-border px-5 py-2.5">
            <div className="grid grid-cols-[minmax(180px,1.3fr)_minmax(140px,1fr)_150px_130px_130px_28px] items-start gap-2">
              <Combobox
                value={l.account_id}
                onChange={(v) => patch(i, { account_id: v })}
                options={accounts.options}
                placeholder={t('expenses.line.account.placeholder')}
                error={errFor(l, 'account_id')}
              />
              <TextField aria-label={t('expenses.line.description')} value={l.description} onChange={(e) => patch(i, { description: e.target.value })} />
              <MoneyInput aria-label={t('expenses.line.amount')} value={l.amount} onChange={(v) => patch(i, { amount: v })} error={errFor(l, 'amount')} />
              <Select value={l.vat_id ?? ''} onChange={(v) => patch(i, { vat_id: v || null })} options={vatOptions} />
              <Select value={l.pph_id ?? ''} onChange={(v) => patch(i, { pph_id: v || null })} options={pphOptions} error={errFor(l, 'tax_ids')} />
              <button
                type="button"
                aria-label={t('expenses.line.remove')}
                title={t('expenses.line.remove')}
                className="mt-2 flex size-6 items-center justify-center rounded-[6px] text-ink-faint hover:bg-raised hover:text-ink disabled:opacity-30"
                disabled={lines.length === 1}
                onClick={() => onChange(lines.filter((_, j) => j !== i))}
              >
                ×
              </button>
            </div>
            {l.vat_id && (
              <div className="pl-1">
                <Checkbox checked={l.ppn_creditable} onChange={(v) => patch(i, { ppn_creditable: v })} label={t('expenses.line.creditable')} />
              </div>
            )}
          </div>
        ))}
        <div className="border-t border-border px-5 pt-3">
          <button type="button" className="text-[13px] font-medium text-ink hover:underline" onClick={add}>
            {t('expenses.line.add')}
          </button>
        </div>
      </div>
    </div>
  )
}

/** The grey totals box (Paper "Totals"): subtotal, DPP, PPN, total, PPh and what is paid to the payee. */
export function ExpenseTotals({ businessId, form }: { businessId: string; form: ExpenseForm }) {
  const t = useT()
  const calc = useExpenseCalc(businessId, form)
  const r = calc.data
  const money = (v: string | undefined) => formatIDR(v ?? '0')
  const hasWh = r && (toCents(r.withholding) ?? 0n) !== 0n
  // DPP nilai lain (11/12) applies when the server's other_dpp differs from the plain DPP.
  const otherDpp = Boolean(r && r.other_dpp !== r.dpp && (toCents(r.other_dpp) ?? 0n) !== (toCents(r.dpp) ?? 0n))
  return (
    <div className="flex flex-col gap-2.5 rounded-[12px] bg-canvas p-5">
      <TotalRow label={t('expenses.totals.subtotal')} value={r ? money(r.subtotal) : money(linesSubtotal(form.lines))} />
      {r && (toCents(r.ppn) ?? 0n) !== 0n && (
        <>
          <TotalRow label={t('expenses.totals.dpp')} value={money(otherDpp ? r.other_dpp : r.dpp)} hint={otherDpp ? '11/12' : undefined} />
          <TotalRow label={t('expenses.totals.ppn')} value={money(r.ppn)} />
        </>
      )}
      <TotalRow
        label={t('expenses.totals.total')}
        value={
          calc.isFetching && !r ? (
            <Spinner size={14} />
          ) : (
            money(r?.total ?? linesSubtotal(form.lines))
          )
        }
        emphasis
      />
      {hasWh && (
        <>
          <TotalRow label={t('expenses.totals.withholding')} value={`−${money(r.withholding)}`} />
          <TotalRow label={t('expenses.totals.due')} value={money(r.amount_due)} className="font-medium" />
        </>
      )}
      {calc.error ? <p className="text-[12px] text-negative">{t('expenses.totals.calcFailed')}</p> : null}
    </div>
  )
}

/** Slip number and date per PPh tax on the form (sent as withholding_slips). */
export function WithholdingSlips({ businessId, form, set }: { businessId: string; form: ExpenseForm; set: Set }) {
  const t = useT()
  const { locale } = useLocale()
  const pph = useTaxOptions(businessId, pphTax)
  const calc = useExpenseCalc(businessId, form)
  const ids = [...new Set(usedLines(form.lines).map((l) => l.pph_id).filter((x): x is string => Boolean(x)))]
  if (ids.length === 0) return null
  return (
    <section className="flex flex-col gap-4 rounded-[12px] border border-border p-5">
      <div className="flex flex-col gap-0.5">
        <p className="text-[14px] leading-[18px] font-semibold text-ink">{t('expenses.wh.title')}</p>
        <p className="text-[12px] leading-4 text-ink-faint">{t('expenses.wh.help')}</p>
      </div>
      {ids.map((id) => {
        const tax = pph.byId.get(id)
        const amt = calc.data?.taxes?.find((x) => x.tax_id === id)
        const slip = form.slips[id] ?? { slip_number: '', slip_date: '' }
        const put = (p: Partial<typeof slip>) => set('slips', { ...form.slips, [id]: { ...slip, ...p } })
        return (
          <div key={id} className="flex flex-col gap-3 border-t border-border pt-3 first-of-type:border-0 first-of-type:pt-0">
            <div className="flex items-baseline justify-between gap-3 text-[13px]">
              <span className="text-ink">
                {tax?.name ?? '…'}
                {tax?.pph_object_code && <span className="ml-2 font-mono text-[12px] text-ink-faint">{tax.pph_object_code}</span>}
              </span>
              <span className="text-ink-dim">
                {tax ? formatRate(tax.rate, locale) : ''} {amt && <Amount value={amt.amount} className="ml-2 text-ink" />}
              </span>
            </div>
            <div className="flex gap-3">
              <TextField fieldClassName="min-w-0 flex-1" label={t('expenses.wh.slipNumber')} value={slip.slip_number} onChange={(e) => put({ slip_number: e.target.value })} />
              <DateInput className="min-w-0 flex-1" label={t('expenses.wh.slipDate')} value={slip.slip_date} onChange={(v) => put({ slip_date: v })} />
            </div>
          </div>
        )
      })}
    </section>
  )
}

/** Receipt uploads through POST /attachments; their ids go with the expense on save. */
export function ReceiptUploads({
  businessId,
  existing,
  added,
  onAdd,
  onRemove,
  readOnly = false,
  entityId,
}: {
  businessId: string
  existing: Attachment[]
  added: Attachment[]
  onAdd?: (a: Attachment) => void
  onRemove?: (a: Attachment) => void
  readOnly?: boolean
  /** Attach straight to this expense (detail page) instead of on save */
  entityId?: string
}) {
  const t = useT()
  const toast = useToast()
  const input = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState(0)
  const all = [...existing, ...added.filter((a) => !existing.some((e) => e.id === a.id))]
  const upload = async (files: FileList | null) => {
    for (const f of Array.from(files ?? [])) {
      const fd = new FormData()
      fd.append('file', f)
      fd.append('entity', 'expense')
      if (entityId) fd.append('entity_id', entityId)
      setBusy((n) => n + 1)
      try {
        onAdd?.(await api.post<Attachment>(biz(businessId, '/attachments'), fd))
      } catch (e) {
        toast.show({ tone: 'error', title: t('expenses.att.failed'), description: `${f.name}: ${errorMessage(e, t)}` })
      } finally {
        setBusy((n) => n - 1)
      }
    }
    if (input.current) input.current.value = ''
  }
  return (
    <section className="flex flex-col gap-3 rounded-[12px] border border-border p-5">
      <div className="flex items-center justify-between gap-3">
        <p className="text-[14px] font-semibold text-ink">{t('expenses.att.title')}</p>
        {!readOnly && <Button size="sm" variant="secondary" label={busy ? t('expenses.att.uploading') : t('expenses.att.add')} loading={busy > 0} onClick={() => input.current?.click()} />}
      </div>
      <input ref={input} type="file" accept="image/*,application/pdf" multiple className="hidden" onChange={(e) => void upload(e.target.files)} />
      {all.length === 0 ? (
        <p className="text-[12px] text-ink-faint">{readOnly ? t('expenses.att.empty') : t('expenses.att.help')}</p>
      ) : (
        all.map((a) => (
          <div key={a.id} className="flex h-8 items-center gap-2 rounded-[6px] border border-border px-2.5">
            <button type="button" onClick={() => void openAttachment(businessId, a.id)} className="min-w-0 flex-1 truncate text-left font-mono text-[12px] text-ink hover:underline">
              {a.file_name}
            </button>
            {!readOnly && onRemove && (
              <button type="button" className="text-[12px] text-ink-faint hover:text-negative" onClick={() => onRemove(a)}>
                {t('expenses.att.remove')}
              </button>
            )}
          </div>
        ))
      )}
    </section>
  )
}

/** The download endpoint answers with a short-lived URL; open it in a new tab. */
export async function openAttachment(businessId: string, id: string): Promise<void> {
  const tab = window.open('', '_blank')
  try {
    const { url } = await api.get<{ url: string }>(biz(businessId, `/attachments/${id}/download`))
    if (tab) tab.location.href = url
    else window.location.assign(url)
  } catch {
    tab?.close()
  }
}
