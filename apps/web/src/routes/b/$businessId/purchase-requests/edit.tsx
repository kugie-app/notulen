import { useCallback, useMemo, useRef, useState, type ReactNode } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { Amount, Badge, Breadcrumb, Button, Combobox, cx, DateInput, Dialog, EmptyState, formatIDR, MoneyInput, PageSpinner, Select, Spinner, Textarea, TextField, TopBar, useToast } from '@notulen/ui'
import { BudgetNote } from '../../../../components/budgets/Impact'
import { isMac } from '../../../../components/CommandPalette'
import { openAttachment } from '../../../../components/expenses/ExpenseFields'
import { QtyInput } from '../../../../components/InventoryLines'
import { FileIcon, PurchaseTotals } from '../../../../components/purchaseRequests/Parts'
import { useDebounced } from '../../../../components/purchases/common'
import { KeyBar, PlanTimeline } from '../../../../components/reimbursements/Shared'
import { api, biz } from '../../../../lib/api'
import { useAutosave } from '../../../../lib/autosave'
import { today } from '../../../../lib/dates'
import { errorMessage } from '../../../../lib/errors'
import { LINE, useKeys, useNextLine } from '../../../../lib/keys'
import {
  blankPurchaseLine,
  isBlankPurchase,
  isUntouched,
  lineAmount,
  PPN_CHOICES,
  prqKeys,
  toPurchaseForm,
  toPurchaseInput,
  usePurchaseRequest,
  usePurchaseRequestOptions,
  usePurchaseRequestPreview,
  type PPN,
  type PurchaseLineForm,
  type PurchaseRequest,
  type PurchaseRequestForm,
  type PurchaseRequestOptions,
  type QuoteFile,
} from '../../../../lib/purchaseRequests'
import { shrinkPhoto } from '../../../../lib/reimbursements'

interface Search {
  id?: string
  copy?: string
}

export const Route = createFileRoute('/b/$businessId/purchase-requests/edit')({
  validateSearch: (s: Record<string, unknown>): Search => ({
    id: typeof s.id === 'string' ? s.id : undefined,
    copy: typeof s.copy === 'string' ? s.copy : undefined,
  }),
  component: EditPage,
})

/** One page for new, draft and returned requests. The first save adds the id to the address without starting over. */
function EditPage() {
  const { businessId } = Route.useParams()
  const { id, copy } = Route.useSearch()
  const t = useT()
  const [session, setSession] = useState({ n: 0, id, copy, created: undefined as string | undefined })
  if (session.id !== id || session.copy !== copy) {
    const own = id !== undefined && id === session.created
    setSession({ n: own ? session.n : session.n + 1, id, copy, created: own ? id : undefined })
  }
  const isNew = session.created !== undefined || (!id && !copy)
  const source = usePurchaseRequest(businessId, isNew ? undefined : (id ?? copy))
  const options = usePurchaseRequestOptions(businessId)
  if (source.error || options.error) return <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
  if (!options.data || (!isNew && !source.data)) return <PageSpinner />
  return (
    <Editor
      key={session.n}
      businessId={businessId}
      options={options.data}
      saved={isNew || copy ? undefined : source.data}
      copied={isNew ? undefined : copy ? source.data : undefined}
      onSession={(created) => setSession((s) => ({ ...s, created }))}
    />
  )
}

const NEW_SUPPLIER = 'new'

function Editor({ businessId, options, saved, copied, onSession }: { businessId: string; options: PurchaseRequestOptions; saved?: PurchaseRequest; copied?: PurchaseRequest; onSession: (id: string) => void }) {
  const t = useT()
  const toast = useToast()
  const navigate = useNavigate()
  const [initial] = useState<PurchaseRequestForm>(() => {
    const f: PurchaseRequestForm = saved
      ? toPurchaseForm(saved)
      : copied
        ? toPurchaseForm(copied, true)
        : { supplier_id: null, supplier_name: '', department_id: options.department_id, needed_by: '', reason: '', ppn: 'none', lines: [], files: [] }
    return f.lines.length ? f : { ...f, lines: [blankPurchaseLine()] }
  })
  const auto = useAutosave<PurchaseRequestForm, PurchaseRequest>({
    businessId,
    path: '/purchase-requests',
    id: saved?.id,
    initial,
    toInput: toPurchaseInput,
    isBlank: isBlankPurchase,
    listKey: prqKeys.all(businessId),
    oneKey: (docId) => prqKeys.one(businessId, docId),
    onCreated: (id) => {
      onSession(id)
      void navigate({ to: '/b/$businessId/purchase-requests/edit', params: { businessId }, search: { id }, replace: true, ignoreBlocker: true })
    },
  })
  const { form, formRef, apply, errors, save } = auto
  const [deleting, setDeleting] = useState(false)
  const [uploading, setUploading] = useState(0)
  const picker = useRef<HTMLInputElement>(null)

  const set = (p: Partial<PurchaseRequestForm>) => {
    apply((f) => ({ ...f, ...p }))
    auto.clearErrors([...Object.keys(p), ...('supplier_name' in p ? ['supplier_id'] : [])])
  }
  const patch = (key: string, p: Partial<PurchaseLineForm>) => {
    const i = form.lines.findIndex((l) => l.key === key)
    apply((f) => ({ ...f, lines: f.lines.map((l) => (l.key === key ? { ...l, ...p } : l)) }))
    auto.clearErrors(['lines', ...Object.keys(p).map((k) => `lines.${i}.${k}`)])
  }
  const addLine = () => apply((f) => ({ ...f, lines: [...f.lines, blankPurchaseLine({ category_id: f.lines[f.lines.length - 1]?.category_id ?? null })] }), false)
  const removeLine = (key: string) => {
    auto.setErrors({})
    apply((f) => ({ ...f, lines: f.lines.filter((l) => l.key !== key) }))
  }
  const nextLine = useNextLine(form.lines.length, addLine)

  // The reason and files don't change the totals or the approvers.
  const previewBody = useDebounced(
    useMemo(() => {
      const { supplier_id, department_id, ppn, lines } = toPurchaseInput(form)
      return { supplier_id, department_id, ppn, lines: lines.map((l) => ({ ...l, description: '' })) }
    }, [form]),
    400,
  )
  const previewKey = JSON.stringify(previewBody)
  // eslint-disable-next-line react-hooks/exhaustive-deps -- a new object only when its content changes
  const stable = useMemo(() => previewBody, [previewKey])
  const preview = usePurchaseRequestPreview(businessId, stable).data

  const suppliers = useMemo(() => {
    const list = options.suppliers.map((s) => ({ value: s.id, label: s.name }))
    return form.supplier_name && !form.supplier_id ? [{ value: NEW_SUPPLIER, label: form.supplier_name, hint: t('prq.edit.supplier.isNew') }, ...list] : list
  }, [options.suppliers, form.supplier_name, form.supplier_id, t])

  const upload = useCallback(
    async (files: FileList | null) => {
      for (const original of Array.from(files ?? [])) {
        setUploading((n) => n + 1)
        try {
          const fd = new FormData()
          fd.append('file', await shrinkPhoto(original))
          fd.append('entity', 'purchase_request')
          const a = await api.post<QuoteFile>(biz(businessId, '/attachments'), fd)
          apply((f) => ({ ...f, files: [...f.files, { id: a.id, file_name: a.file_name }] }))
        } catch (e) {
          toast.show({ tone: 'error', title: original.name, description: errorMessage(e, t) })
        } finally {
          setUploading((n) => n - 1)
        }
      }
    },
    [apply, businessId, t, toast],
  )

  const submit = async () => {
    if (uploading > 0 || auto.submitting) return
    if (formRef.current.lines.length > 1 && formRef.current.lines.some(isUntouched)) {
      apply((f) => {
        const kept = f.lines.filter((l) => !isUntouched(l))
        return { ...f, lines: kept.length ? kept : f.lines.slice(0, 1) }
      })
    }
    const r = await auto.submit({ supplier_id: t('error.required'), reason: t('error.required'), 'lines.0.description': t('error.required') })
    if (r) void navigate({ to: '/b/$businessId/purchase-requests/$requestId', params: { businessId, requestId: r.id }, search: { sent: true }, replace: true, ignoreBlocker: true })
  }
  const discard = async () => {
    if (await auto.discard(form.files.map((f) => f.id))) void navigate({ to: '/b/$businessId/purchase-requests', params: { businessId }, replace: true, ignoreBlocker: true })
    else setDeleting(false)
  }
  useKeys({ 'mod+enter': () => void submit() })

  const returned = saved?.status === 'returned'
  const canDelete = !saved || (saved.status === 'draft' && !saved.number)
  const sendLabel = returned ? t('rmb.edit.resubmit') : t('rmb.edit.submit')
  const state = save === 'saving' ? t('rmb.edit.saving') : save === 'failed' ? t('rmb.edit.unsaved') : save === 'saved' ? t('rmb.edit.saved') : ''
  const busy = auto.submitting || uploading > 0

  return (
    <div className="flex min-h-full flex-1 flex-col">
      <TopBar
        className="max-md:px-5"
        title={
          <>
            <Breadcrumb
              items={[
                <Link key="list" to="/b/$businessId/purchase-requests" params={{ businessId }} className="hover:text-ink">
                  <span className="max-md:sr-only">{t('nav.purchaseRequests')}</span>
                  <span aria-hidden className="md:hidden">
                    ←
                  </span>
                </Link>,
                saved?.number || t('prq.form'),
              ]}
            />
            <Badge className="self-center max-md:hidden" tone={returned ? 'warning' : 'neutral'}>
              {t(returned ? 'rmb.status.returned' : 'rmb.status.draft')}
            </Badge>
            <span aria-live="polite" className={cx('truncate text-[13px] font-normal max-md:text-[12px]', save === 'failed' ? 'text-warning' : 'text-ink-dim')}>
              {state}
            </span>
          </>
        }
        actions={
          <div className="hidden items-center gap-2 md:flex">
            {canDelete && save !== 'idle' && <Button size="sm" variant="ghost" label={t('rmb.edit.delete')} onClick={() => setDeleting(true)} />}
            <Button size="sm" label={sendLabel} shortcut={isMac ? '⌘↵' : 'Ctrl ↵'} loading={auto.submitting} disabled={busy} onClick={() => void submit()} />
          </div>
        }
      />
      <div className="grid flex-1 grid-cols-1 content-start items-start gap-6 px-5 py-6 md:px-8 md:py-7 xl:grid-cols-[minmax(0,1fr)_340px] xl:gap-8">
        <div className="flex min-w-0 flex-col gap-6">
          {returned && saved.note && (
            <div className="flex flex-col gap-1 rounded-[10px] border border-warning/40 bg-warning-tint px-4 py-3 text-[13px]">
              <p className="font-medium text-ink">{t('rmb.edit.returned', { name: saved.note_by })}</p>
              <p className="whitespace-pre-line text-ink">{saved.note}</p>
            </div>
          )}
          {copied && <p className="rounded-[10px] bg-canvas px-4 py-3 text-[13px] text-ink-dim">{t('prq.edit.copied')}</p>}
          <div className="flex flex-col gap-4 md:flex-row">
            <Combobox
              className="md:flex-[2]"
              label={t('prq.edit.supplier')}
              placeholder={t('prq.edit.supplier.placeholder')}
              value={form.supplier_id ?? (form.supplier_name ? NEW_SUPPLIER : null)}
              options={suppliers}
              onChange={(v) => {
                if (v === NEW_SUPPLIER) return
                set({ supplier_id: v, supplier_name: '', ...(v ? { ppn: options.suppliers.find((s) => s.id === v)?.ppn ?? form.ppn } : {}) })
              }}
              create={{ label: (q) => (q ? t('prq.edit.supplier.new', { name: q }) : ''), onCreate: (name) => set({ supplier_id: null, supplier_name: name }) }}
              helper={form.supplier_name && !form.supplier_id ? t('prq.edit.supplier.help') : undefined}
              error={errors.supplier_id ?? errors.supplier_name}
            />
            {options.departments.length > 0 && (
              <Select
                className="md:flex-1"
                label={t('rmb.edit.department')}
                placeholder={t('rmb.edit.department.placeholder')}
                value={form.department_id}
                onChange={(v) => set({ department_id: v })}
                options={options.departments.map((d) => ({ value: d.id, label: d.name }))}
                error={errors.department_id}
              />
            )}
            <DateInput className="md:w-[160px]" label={t('prq.edit.neededBy')} value={form.needed_by} min={today()} onChange={(v) => set({ needed_by: v })} error={errors.needed_by} />
          </div>

          <div className="flex flex-col gap-3">
            <div className="rounded-[10px] border border-border" onKeyDown={nextLine}>
              <div className={cx(COLS, 'hidden h-8 items-center border-b border-border bg-canvas px-4 text-[12px] text-ink-faint md:grid')}>
                <span>{t('prq.edit.item')}</span>
                <span className="text-right">{t('prq.edit.qty')}</span>
                <span>{t('prq.edit.unit')}</span>
                <span className="text-right">{t('prq.edit.price')}</span>
                <span className="text-right">{t('prq.tot.total')}</span>
                <span />
              </div>
              {form.lines.map((l, i) => (
                <LineRow key={l.key} line={l} options={options} error={(f) => errors[`lines.${i}.${f}`]} onChange={(p) => patch(l.key, p)} onRemove={form.lines.length > 1 ? () => removeLine(l.key) : undefined} />
              ))}
              <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5">
                <button type="button" className="py-1 text-[13px] font-medium text-ink hover:underline" onClick={addLine}>
                  {t('prq.edit.add')}
                </button>
                <Select<PPN> className="w-[230px]" value={form.ppn} onChange={(v) => set({ ppn: v })} options={PPN_CHOICES.map((x) => ({ value: x, label: t(`prq.ppn.${x}`) }))} error={errors.ppn} />
              </div>
            </div>
            {errors.lines && <p className="text-[12px] text-negative">{errors.lines}</p>}
          </div>

          <Textarea label={t('prq.edit.reason')} helper={t('prq.edit.reason.help')} placeholder={t('prq.edit.reason.placeholder')} rows={3} maxLength={2000} value={form.reason} onChange={(e) => set({ reason: e.target.value })} error={errors.reason} />

          <section className="flex flex-col gap-2">
            <h2 className="text-[13px] font-medium text-ink">{t('prq.edit.files')}</h2>
            <div className="flex flex-wrap items-center gap-2">
              {form.files.map((f) => (
                <span key={f.id} className="flex h-9 max-w-full items-center gap-2 rounded-[8px] border border-border pr-1.5 pl-3 text-[13px] text-ink">
                  <FileIcon />
                  <button type="button" className="truncate hover:underline" onClick={() => void openAttachment(businessId, f.id)}>
                    {f.file_name}
                  </button>
                  <button
                    type="button"
                    aria-label={t('common.delete')}
                    title={t('common.delete')}
                    className="flex size-6 items-center justify-center rounded-[6px] text-ink-faint hover:bg-raised hover:text-ink"
                    onClick={() => set({ files: form.files.filter((x) => x.id !== f.id) })}
                  >
                    ×
                  </button>
                </span>
              ))}
              {uploading > 0 && <Spinner size={14} />}
              <button type="button" className="flex h-9 items-center rounded-[8px] border border-dashed border-border-strong px-3 text-[13px] text-ink-dim hover:text-ink" onClick={() => picker.current?.click()}>
                {t('prq.edit.attach')}
              </button>
            </div>
            {errors.attachment_ids && <p className="text-[12px] text-negative">{errors.attachment_ids}</p>}
          </section>
        </div>

        <aside className="flex min-w-0 flex-col gap-4">
          {preview && (
            <>
              <section className="flex flex-col gap-3.5 rounded-[12px] border border-border p-5">
                <div className="flex flex-col gap-0.5">
                  <h2 className="text-[14px] font-semibold text-ink">{preview.steps.length ? t('prq.need', { n: preview.steps.length }) : t('rmb.edit.after')}</h2>
                  {preview.steps.length > 0 && (preview.over_budget_owner || preview.above) && (
                    <p className="text-[13px] leading-[18px] text-ink-dim">{preview.over_budget_owner ? t('prq.need.budget') : t('prq.need.above', { amount: formatIDR(preview.above) })}</p>
                  )}
                </div>
                <PlanTimeline steps={preview.steps} last={{ title: t('prq.step.order') }} />
                <BudgetNote budget={preview.budget} />
              </section>
              <PurchaseTotals v={preview} />
            </>
          )}
          {canDelete && save !== 'idle' && <Button className="md:hidden" variant="ghost" label={t('rmb.edit.delete')} onClick={() => setDeleting(true)} />}
        </aside>
      </div>
      <div className="sticky bottom-0 border-t border-border bg-surface px-5 pt-3 pb-[max(1rem,env(safe-area-inset-bottom))] md:hidden">
        <Button fullWidth className="!h-12" label={sendLabel} loading={auto.submitting} disabled={busy} onClick={() => void submit()} />
      </div>
      <KeyBar
        keys={[
          ['↵', t('rmb.key.nextLine')],
          [isMac ? '⌘↵' : 'Ctrl ↵', t('rmb.key.submit')],
        ]}
      />
      <input
        ref={picker}
        type="file"
        accept="image/*,application/pdf"
        multiple
        hidden
        onChange={(e) => {
          void upload(e.target.files).then(() => {
            if (picker.current) picker.current.value = ''
          })
        }}
      />
      <Dialog
        open={deleting}
        onClose={() => setDeleting(false)}
        size="sm"
        title={t('rmb.edit.delete')}
        description={t('prq.edit.delete.body')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setDeleting(false)} />
            <Button variant="danger" label={t('rmb.edit.delete')} onClick={() => void discard()} />
          </>
        }
      />
    </div>
  )
}

const COLS = 'md:grid-cols-[minmax(170px,1fr)_72px_96px_136px_108px_20px] gap-2.5'

/** The column title is above the table on larger screens, and above each field on phones. */
function Cell({ label, className, children }: { label: string; className?: string; children: ReactNode }) {
  return (
    <div className={cx('flex min-w-0 flex-col gap-1', className)}>
      <span aria-hidden className="text-[12px] text-ink-dim md:hidden">
        {label}
      </span>
      {children}
    </div>
  )
}

/** On phones the fields stack; on larger screens they form one row, with the category below the item. */
function LineRow({ line, options, error, onChange, onRemove }: { line: PurchaseLineForm; options: PurchaseRequestOptions; error: (f: string) => string | undefined; onChange: (p: Partial<PurchaseLineForm>) => void; onRemove?: () => void }) {
  const t = useT()
  return (
    <div {...LINE} className={cx(COLS, 'grid grid-cols-[72px_1fr] items-start border-b border-border px-4 py-3')}>
      <div className="col-span-2 flex min-w-0 flex-col gap-2 md:col-span-1">
        <TextField aria-label={t('prq.edit.item')} placeholder={t('prq.edit.item.placeholder')} maxLength={500} value={line.description} onChange={(e) => onChange({ description: e.target.value })} error={error('description')} />
        <Select placeholder={t('rmb.edit.category.placeholder')} value={line.category_id} onChange={(v) => onChange({ category_id: v })} options={options.categories.map((c) => ({ value: c.id, label: c.name }))} error={error('category_id')} />
      </div>
      <Cell label={t('prq.edit.qty')}>
        <QtyInput aria-label={t('prq.edit.qty')} value={line.qty} onChange={(v) => onChange({ qty: v })} error={error('qty')} />
      </Cell>
      <Cell label={t('prq.edit.unit')}>
        <Select value={line.unit_id ?? ''} onChange={(v) => onChange({ unit_id: v || null })} options={[{ value: '', label: '–' }, ...options.units.map((u) => ({ value: u.id, label: u.name }))]} error={error('unit_id')} />
      </Cell>
      <Cell label={t('prq.edit.price')} className="max-md:col-span-2">
        <MoneyInput aria-label={t('prq.edit.price')} value={line.unit_price} onChange={(v) => onChange({ unit_price: v })} error={error('unit_price')} />
      </Cell>
      <div className="flex h-9 items-center justify-end max-md:col-span-2 max-md:justify-between">
        <span className="text-[13px] text-ink-dim md:hidden">{t('prq.tot.total')}</span>
        <Amount value={lineAmount(line.qty, line.unit_price)} symbol={false} className="text-[13px] font-medium" />
      </div>
      {onRemove ? (
        <button type="button" aria-label={t('prq.edit.remove')} title={t('prq.edit.remove')} onClick={onRemove} className="text-[13px] text-ink-faint hover:text-ink max-md:col-span-2 max-md:justify-self-start md:mt-1.5 md:flex md:size-6 md:items-center md:justify-center md:rounded-[6px] md:hover:bg-raised">
          <span className="md:hidden">{t('prq.edit.remove')}</span>
          <span aria-hidden className="max-md:hidden">
            ×
          </span>
        </button>
      ) : (
        <span className="max-md:hidden" />
      )}
    </div>
  )
}
