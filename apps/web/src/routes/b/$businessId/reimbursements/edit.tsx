import { useEffect, useMemo, useRef, useState, type DragEvent } from 'react'
import { createFileRoute, Link, useBlocker, useNavigate } from '@tanstack/react-router'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Amount, Badge, Breadcrumb, Button, cx, DateInput, Dialog, EmptyState, formatIDR, MoneyInput, PageSpinner, Select, TextField, TopBar, TotalRow } from '@notulen/ui'
import { isMac } from '../../../../components/CommandPalette'
import { BudgetNote } from '../../../../components/budgets/Impact'
import { useDebounced } from '../../../../components/purchases/common'
import { LineSheet, UploadState } from '../../../../components/reimbursements/LineSheet'
import { DuplicateNote, KeyBar, PayoutHint, PlanTimeline, ReceiptImage } from '../../../../components/reimbursements/Shared'
import { useEditor } from '../../../../components/reimbursements/useEditor'
import { today } from '../../../../lib/dates'
import { onlyReimbursements } from '../../../../lib/grants'
import { LINE, useKeys, useNextLine } from '../../../../lib/keys'
import { useBusiness } from '../../../../lib/queries'
import { blankLine, formTotal, needsReceipt, toForm, useReimbursement, useReimbursementOptions, useReimbursementPreview, type LineForm, type Reimbursement, type ReimbursementForm, type ReimbursementOptions } from '../../../../lib/reimbursements'

interface Search {
  id?: string
  copy?: string
}

export const Route = createFileRoute('/b/$businessId/reimbursements/edit')({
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
  const source = useReimbursement(businessId, isNew ? undefined : (id ?? copy))
  const options = useReimbursementOptions(businessId)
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

function Editor({ businessId, options, saved, copied, onSession }: { businessId: string; options: ReimbursementOptions; saved?: Reimbursement; copied?: Reimbursement; onSession: (id: string) => void }) {
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const own = onlyReimbursements(useBusiness(businessId).data?.grants)
  const [initial] = useState<ReimbursementForm>(() => {
    const f = saved ? toForm(saved) : copied ? toForm(copied, true) : { title: '', department_id: options.department_id, lines: [] }
    return f.lines.length ? f : { ...f, lines: [blankLine({ date: today() })] }
  })
  const editor = useEditor({
    businessId,
    id: saved?.id,
    initial,
    onCreated: (id) => {
      onSession(id)
      void navigate({ to: '/b/$businessId/reimbursements/edit', params: { businessId }, search: { id }, replace: true, ignoreBlocker: true })
    },
  })
  const { form, errors } = editor
  const [active, setActive] = useState<string | undefined>(form.lines[0]?.key)
  const [sheet, setSheet] = useState<string>()
  const [deleting, setDeleting] = useState(false)
  const [dragging, setDragging] = useState(false)
  const picker = useRef<HTMLInputElement>(null)
  const camera = useRef<HTMLInputElement>(null)
  const total = formTotal(form)
  const preview = useDebounced(
    useMemo(() => ({ department_id: form.department_id, lines: form.lines.map((l) => ({ category_id: l.category_id, amount: l.amount || '0' })) }), [form.department_id, form.lines]),
    400,
  )
  const plan = useReimbursementPreview(businessId, preview)
  const current = form.lines.find((l) => l.key === active) ?? form.lines[0]
  const sheetLine = form.lines.find((l) => l.key === sheet)
  const pending = form.lines.some((l) => l.file)
  const canSend = !pending && !editor.submitting

  // Photos that are not on the server yet would be lost by leaving.
  const blocker = useBlocker({ shouldBlockFn: ({ current: c, next }) => pending && c.pathname !== next.pathname, withResolver: true, enableBeforeUnload: false })

  const add = (files: FileList | File[] | null | undefined, open = false) => {
    const list = Array.from(files ?? []).filter((f) => f.type.startsWith('image/') || f.type === 'application/pdf' || /\.(heic|heif|pdf)$/i.test(f.name))
    const key = list.length ? editor.addFiles(list) : undefined
    if (!key) return
    setActive(key)
    if (open && list.length === 1) setSheet(key)
  }
  const addRef = useRef(add)
  useEffect(() => {
    addRef.current = add
  })
  useEffect(() => {
    const onPaste = (e: ClipboardEvent) => {
      if (!e.clipboardData?.files.length || document.querySelector('[role="dialog"]')) return
      e.preventDefault()
      addRef.current(e.clipboardData.files)
    }
    window.addEventListener('paste', onPaste)
    return () => window.removeEventListener('paste', onPaste)
  }, [])

  const submit = async () => {
    if (!canSend) return
    const r = await editor.submit()
    if (r) void navigate({ to: '/b/$businessId/reimbursements/$reimbursementId', params: { businessId, reimbursementId: r.id }, search: { sent: true }, replace: true, ignoreBlocker: true })
  }
  const discard = async () => {
    if (await editor.discard()) void navigate({ to: '/b/$businessId/reimbursements', params: { businessId }, replace: true, ignoreBlocker: true })
    else setDeleting(false)
  }
  useKeys({ 'mod+enter': () => void submit() })
  const nextLine = useNextLine(form.lines.length, () => setActive(editor.addLine()))

  const drop = {
    onDragOver: (e: DragEvent) => {
      if (!e.dataTransfer.types.includes('Files')) return
      e.preventDefault()
      setDragging(true)
    },
    onDragLeave: (e: DragEvent) => {
      if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDragging(false)
    },
    onDrop: (e: DragEvent) => {
      if (!e.dataTransfer.files.length) return
      e.preventDefault()
      setDragging(false)
      add(e.dataTransfer.files)
    },
  }
  const returned = saved?.status === 'returned'
  const canDelete = !saved || (saved.status === 'draft' && !saved.number)
  const sendLabel = returned ? t('rmb.edit.resubmit') : t('rmb.edit.submit')
  const state = editor.save === 'saving' ? t('rmb.edit.saving') : editor.save === 'failed' ? t('rmb.edit.unsaved') : editor.save === 'saved' ? t('rmb.edit.saved') : ''
  const receipts = form.lines.filter((l) => l.attachment_id || l.file).length

  return (
    <div className="flex min-h-full flex-1 flex-col" {...drop}>
      <TopBar
        className="max-md:px-5"
        title={
          <>
            <Breadcrumb
              items={[
                <Link key="list" to="/b/$businessId/reimbursements" params={{ businessId }} className="hover:text-ink">
                  <span className="max-md:sr-only">{t(own ? 'nav.myReimbursements' : 'nav.reimbursements')}</span>
                  <span aria-hidden className="md:hidden">
                    ←
                  </span>
                </Link>,
                saved?.number || t('rmb.new'),
              ]}
            />
            <Badge className="self-center max-md:hidden" tone={returned ? 'warning' : 'neutral'}>
              {t(returned ? 'rmb.status.returned' : 'rmb.status.draft')}
            </Badge>
            <span aria-live="polite" className={cx('truncate text-[13px] font-normal max-md:text-[12px]', editor.save === 'failed' ? 'text-warning' : 'text-ink-dim')}>
              {state}
            </span>
          </>
        }
        actions={
          <div className="hidden items-center gap-2 md:flex">
            {canDelete && editor.save !== 'idle' && <Button size="sm" variant="ghost" label={t('rmb.edit.delete')} onClick={() => setDeleting(true)} />}
            <Button size="sm" label={sendLabel} shortcut={isMac ? '⌘↵' : 'Ctrl ↵'} loading={editor.submitting} disabled={!canSend} onClick={() => void submit()} />
          </div>
        }
      />
      <div className="grid flex-1 grid-cols-1 items-start gap-6 px-5 py-6 md:px-8 md:py-7 xl:grid-cols-[minmax(0,1fr)_340px] xl:gap-8">
        <div className="flex min-w-0 flex-col gap-6">
          {returned && saved.note && (
            <div className="flex flex-col gap-1 rounded-[10px] border border-warning/40 bg-warning-tint px-4 py-3 text-[13px]">
              <p className="font-medium text-ink">{t('rmb.edit.returned', { name: saved.note_by })}</p>
              <p className="whitespace-pre-line text-ink">{saved.note}</p>
            </div>
          )}
          {copied && <p className="rounded-[10px] bg-canvas px-4 py-3 text-[13px] text-ink-dim">{t('rmb.edit.copied')}</p>}
          {editor.failedUploads > 0 && (
            <div role="status" className="flex flex-wrap items-center gap-3 rounded-[10px] border border-warning/40 bg-warning-tint px-4 py-3 text-[13px]">
              <div className="flex min-w-[200px] flex-1 flex-col gap-0.5">
                <p className="font-medium text-ink">{t('rmb.edit.offline.title')}</p>
                <p className="text-ink-dim">{t('rmb.edit.offline.body', { n: editor.failedUploads })}</p>
              </div>
              <Button size="sm" variant="secondary" label={t('rmb.edit.retry')} onClick={editor.retry} />
            </div>
          )}
          <div className="flex flex-col gap-4 md:flex-row">
            <TextField fieldClassName="flex-[2]" label={t('rmb.edit.title')} placeholder={t('rmb.edit.title.placeholder')} maxLength={200} value={form.title} onChange={(e) => editor.set({ title: e.target.value })} error={errors.title} />
            {options.departments.length > 0 && (
              <Select
                className="flex-1"
                label={t('rmb.edit.department')}
                placeholder={t('rmb.edit.department.placeholder')}
                value={form.department_id}
                onChange={(v) => editor.set({ department_id: v })}
                options={options.departments.map((d) => ({ value: d.id, label: d.name }))}
                error={errors.department_id}
              />
            )}
          </div>

          {/* Phones: cards that open one receipt at a time. */}
          <div className="flex flex-col md:hidden">
            {form.lines.map((l, i) => (
              <button key={l.key} type="button" onClick={() => setSheet(l.key)} className="flex items-center gap-3 border-b border-border py-3 text-left">
                <Thumb businessId={businessId} line={l} local={editor.previews[l.key]} />
                <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className={cx('truncate text-[15px]', l.description ? 'text-ink' : 'text-ink-faint')}>{l.description || t('rmb.edit.description.placeholder')}</span>
                  <span className="truncate text-[13px] text-ink-dim">
                    {[l.date && formatDate(l.date, locale, 'short'), options.categories.find((c) => c.id === l.category_id)?.name].filter(Boolean).join(' · ')}
                  </span>
                  <UploadState line={l} />
                  {hasError(errors, i) && <span className="text-[12px] text-negative">{t('error.invalid')}</span>}
                  <DuplicateText line={l} />
                </span>
                <Amount value={l.amount || '0'} symbol={false} className="text-[15px]" />
              </button>
            ))}
            <div className="mt-4 flex gap-3">
              <Button className="!h-12 flex-1" variant="secondary" label={t('rmb.edit.camera')} onClick={() => camera.current?.click()} />
              <Button className="!h-12 flex-1" variant="secondary" label={t('rmb.edit.gallery')} onClick={() => picker.current?.click()} />
            </div>
            <button
              type="button"
              className="mt-3 py-2 text-[14px] text-ink-dim"
              onClick={() => {
                const blank = form.lines.find((l) => !l.attachment_id && !l.file && !l.description && !l.amount)
                setSheet(blank?.key ?? editor.addLine())
              }}
            >
              {t('rmb.edit.noReceipt')}
            </button>
          </div>

          {/* Larger screens: every receipt on its own row. */}
          <div className="hidden overflow-x-auto rounded-[10px] border border-border md:block" onKeyDown={nextLine}>
            <div className="min-w-[720px]">
              <div className={cx(COLS, 'h-8 items-center border-b border-border bg-canvas px-4 text-[12px] text-ink-faint')}>
                <span>{t('rmb.edit.receipt')}</span>
                <span>{t('rmb.edit.description')}</span>
                <span>{t('rmb.col.date')}</span>
                <span>{t('rmb.edit.category')}</span>
                <span className="text-right">{t('rmb.col.amount')}</span>
                <span />
              </div>
              {form.lines.map((l, i) => (
                <LineRow key={l.key} businessId={businessId} editor={editor} line={l} index={i} options={options} active={l.key === current?.key} onFocus={() => setActive(l.key)} />
              ))}
              {form.lines.length === 0 && <EmptyState title={t('rmb.edit.empty')} className="py-8" />}
            </div>
          </div>
          {errors.lines && <p className="-mt-3 text-[12px] text-negative">{errors.lines}</p>}

          <div className={cx('hidden flex-wrap items-center justify-center gap-x-4 gap-y-3 rounded-[10px] border border-dashed px-5 py-7 transition-colors md:flex', dragging ? 'border-ink bg-canvas' : 'border-border-strong')}>
            <Button size="sm" variant="secondary" label={t('rmb.edit.pick')} onClick={() => picker.current?.click()} />
            <span className="text-[13px] text-ink-dim">{t('rmb.edit.drop', { key: isMac ? '⌘V' : 'Ctrl V' })}</span>
            <button type="button" className="text-[13px] font-medium text-ink hover:underline" onClick={() => setActive(editor.addLine())}>
              {t('rmb.edit.noReceipt')}
            </button>
          </div>
        </div>

        <aside className="flex min-w-0 flex-col gap-4">
          {current && (current.attachment_id || current.file) && (
            <div className="hidden justify-center rounded-[12px] bg-raised p-5 xl:flex">
              <ReceiptImage key={current.attachment_id ?? current.key} businessId={businessId} file={current} local={editor.previews[current.key]} fit="contain" className="max-h-[320px] min-h-[120px] w-full" />
            </div>
          )}
          <section className="flex flex-col gap-3.5 rounded-[12px] border border-border p-5">
            <h2 className="text-[14px] font-semibold text-ink">{t('rmb.edit.after')}</h2>
            {plan.data && <PlanTimeline steps={plan.data.steps} last={{ title: t('rmb.step.pay'), detail: <PayoutHint businessId={businessId} bank={options.payout.bank} account={options.payout.account} /> }} />}
            <BudgetNote budget={plan.data?.budget} />
          </section>
          <div className="flex flex-col gap-2.5 rounded-[12px] bg-canvas p-5">
            <TotalRow label={t('rmb.edit.count')} value={String(receipts)} />
            <TotalRow label={t('rmb.edit.total')} value={formatIDR(total)} emphasis />
          </div>
          {canDelete && editor.save !== 'idle' && <Button className="md:hidden" variant="ghost" label={t('rmb.edit.delete')} onClick={() => setDeleting(true)} />}
        </aside>
      </div>
      <div className="sticky bottom-0 border-t border-border bg-surface px-5 pt-3 pb-[max(1rem,env(safe-area-inset-bottom))] md:hidden">
        <Button fullWidth className="!h-12" label={sendLabel} loading={editor.submitting} disabled={!canSend} onClick={() => void submit()} />
      </div>
      <KeyBar
        keys={[
          [isMac ? '⌘V' : 'Ctrl V', t('rmb.key.paste')],
          [isMac ? '⌘↵' : 'Ctrl ↵', t('rmb.key.submit')],
        ]}
      />
      {sheetLine && <LineSheet key={sheetLine.key} businessId={businessId} editor={editor} line={sheetLine} options={options} onClose={() => setSheet(undefined)} />}
      <input
        ref={picker}
        type="file"
        accept="image/*,application/pdf"
        multiple
        hidden
        onChange={(e) => {
          add(e.target.files, window.innerWidth < 768)
          e.target.value = ''
        }}
      />
      <input
        ref={camera}
        type="file"
        accept="image/*"
        capture="environment"
        hidden
        onChange={(e) => {
          add(e.target.files, true)
          e.target.value = ''
        }}
      />
      <Dialog
        open={deleting}
        onClose={() => setDeleting(false)}
        size="sm"
        title={t('rmb.edit.delete')}
        description={t('rmb.edit.delete.body')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setDeleting(false)} />
            <Button variant="danger" label={t('rmb.edit.delete')} onClick={() => void discard()} />
          </>
        }
      />
      <Dialog
        open={blocker.status === 'blocked'}
        onClose={() => blocker.reset?.()}
        size="sm"
        title={t('rmb.edit.offline.title')}
        description={t('form.unsaved.body')}
        footer={
          <>
            <Button variant="ghost" label={t('form.unsaved.leave')} onClick={() => blocker.proceed?.()} />
            <Button label={t('form.unsaved.stay')} onClick={() => blocker.reset?.()} />
          </>
        }
      />
    </div>
  )
}

const COLS = 'grid grid-cols-[56px_minmax(150px,1fr)_132px_136px_142px_20px] gap-2.5'

const hasError = (errors: Record<string, string>, i: number) => Object.keys(errors).some((k) => k.startsWith(`lines.${i}.`))

function DuplicateText({ line }: { line: LineForm }) {
  const t = useT()
  if (!line.duplicate) return null
  return <span className="text-[12px] leading-4 text-warning">{line.duplicate.number ? t('rmb.duplicate', { number: line.duplicate.number }) : t('rmb.duplicate.draft')}</span>
}

function Thumb({ businessId, line, local, onClick }: { businessId: string; line: LineForm; local?: string; onClick?: () => void }) {
  const t = useT()
  const box = 'h-12 w-14 shrink-0 rounded-[4px] border border-border'
  if (line.attachment_id || line.file) return <ReceiptImage businessId={businessId} file={line} local={local} className={box} />
  if (!onClick) return <span className={cx(box, 'border-dashed')} />
  return (
    <button type="button" aria-label={t('rmb.edit.addReceipt')} title={t('rmb.edit.addReceipt')} onClick={onClick} className={cx(box, 'flex items-center justify-center border-dashed border-border-strong text-[18px] text-ink-faint hover:bg-canvas hover:text-ink')}>
      +
    </button>
  )
}

function LineRow({ businessId, editor, line, index, options, active, onFocus }: { businessId: string; editor: ReturnType<typeof useEditor>; line: LineForm; index: number; options: ReimbursementOptions; active: boolean; onFocus: () => void }) {
  const t = useT()
  const input = useRef<HTMLInputElement>(null)
  const err = (f: string) => editor.errors[`lines.${index}.${f}`]
  const hasFile = Boolean(line.attachment_id || line.file)
  const started = Boolean(line.amount || line.description)
  const over = needsReceipt(line.amount, options.receipt_required_over)
  return (
    <div {...LINE} onFocus={onFocus} onClick={onFocus} className={cx('flex flex-col gap-2 border-b border-l-2 border-b-border px-4 py-3 pl-3.5 last:border-b-0', active ? 'border-l-ink bg-canvas' : 'border-l-transparent')}>
      <div className={cx(COLS, 'items-start')}>
        <Thumb businessId={businessId} line={line} local={editor.previews[line.key]} onClick={() => input.current?.click()} />
        <TextField fieldClassName="mt-1.5" aria-label={t('rmb.edit.description')} placeholder={t('rmb.edit.description.placeholder')} value={line.description} onChange={(e) => editor.patch(line.key, { description: e.target.value })} error={err('description')} />
        <DateInput className="mt-1.5" aria-label={t('rmb.edit.date')} value={line.date} max={today()} onChange={(v) => editor.patch(line.key, { date: v })} error={err('date')} />
        <Select className="mt-1.5" placeholder={t('rmb.edit.category')} value={line.category_id} onChange={(v) => editor.patch(line.key, { category_id: v })} options={options.categories.map((c) => ({ value: c.id, label: c.name }))} error={err('category_id')} />
        <MoneyInput className="mt-1.5" aria-label={t('rmb.edit.amount')} value={line.amount} onChange={(v) => editor.patch(line.key, { amount: v })} error={err('amount')} />
        <button type="button" aria-label={t('rmb.edit.remove')} title={t('rmb.edit.remove')} onClick={() => editor.removeLine(line.key)} className="mt-3 flex size-6 items-center justify-center rounded-[6px] text-ink-faint hover:bg-raised hover:text-ink">
          ×
        </button>
      </div>
      {!hasFile && started && (
        <div className="pl-[66px]">
          {over ? (
            <p className={cx('text-[12px]', err('attachment_id') ? 'text-negative' : 'text-ink-dim')}>{t('rmb.edit.needReceipt', { amount: formatIDR(options.receipt_required_over) })}</p>
          ) : (
            <TextField aria-label={t('rmb.edit.reason')} placeholder={t('rmb.edit.reason')} value={line.no_receipt_reason} onChange={(e) => editor.patch(line.key, { no_receipt_reason: e.target.value })} error={err('no_receipt_reason')} />
          )}
        </div>
      )}
      {(line.upload || line.duplicate) && (
        <div className="flex flex-col gap-1 pl-[66px]">
          <UploadState line={line} />
          <DuplicateNote businessId={businessId} duplicate={line.duplicate} />
        </div>
      )}
      <input
        ref={input}
        type="file"
        accept="image/*,application/pdf"
        hidden
        onChange={(e) => {
          const f = e.target.files?.[0]
          if (f) editor.attach(line.key, f)
          e.target.value = ''
        }}
      />
    </div>
  )
}
