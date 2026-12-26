import { useRef } from 'react'
import { useT } from '@notulen/i18n'
import { Button, cx, DateInput, formatIDR, MoneyInput, Spinner, TextField } from '@notulen/ui'
import { today } from '../../lib/dates'
import { needsReceipt, type LineForm, type ReimbursementOptions } from '../../lib/reimbursements'
import { DuplicateNote, ReceiptImage } from './Shared'
import type { Editor } from './useEditor'

/** One receipt filling the screen, for phones: big amount, category buttons, then the rest. */
export function LineSheet({ businessId, editor, line, options, onClose }: { businessId: string; editor: Editor; line: LineForm; options: ReimbursementOptions; onClose: () => void }) {
  const t = useT()
  const camera = useRef<HTMLInputElement>(null)
  const i = editor.form.lines.findIndex((l) => l.key === line.key)
  const err = (f: string) => editor.errors[`lines.${i}.${f}`]
  const over = needsReceipt(line.amount, options.receipt_required_over)
  const hasFile = Boolean(line.attachment_id || line.file)
  return (
    <div role="dialog" aria-modal="true" aria-label={t('rmb.edit.lineOf', { i: i + 1, n: editor.form.lines.length })} className="fixed inset-0 z-40 flex flex-col bg-surface font-sans md:hidden">
      <header className="grid h-12 shrink-0 grid-cols-[1fr_auto_1fr] items-center px-5 text-[15px]">
        <button type="button" className="justify-self-start py-2 text-ink-dim" onClick={onClose}>
          {t('rmb.edit.back')}
        </button>
        <p className="font-medium text-ink">{t('rmb.edit.lineOf', { i: i + 1, n: editor.form.lines.length })}</p>
        <button
          type="button"
          className="justify-self-end py-2 text-ink-dim"
          onClick={() => {
            editor.removeLine(line.key)
            onClose()
          }}
        >
          {t('common.delete')}
        </button>
      </header>
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        {hasFile && (
          <div className="relative flex shrink-0 justify-center bg-raised px-5 pt-5">
            <ReceiptImage businessId={businessId} file={line} local={editor.previews[line.key]} className="h-[160px] w-[200px]" />
            {line.upload && <UploadState line={line} className="absolute right-3 bottom-3 rounded-[6px] bg-surface px-2 py-1" />}
          </div>
        )}
        <div className="flex flex-col gap-6 px-5 py-6">
          <DuplicateNote businessId={businessId} duplicate={line.duplicate} />
          <MoneyInput
            label={t('rmb.edit.amount')}
            value={line.amount}
            onChange={(v) => editor.patch(line.key, { amount: v })}
            error={err('amount')}
            className="[&_input]:!text-left [&_input]:!text-[28px] [&_input]:!font-semibold [&_input]:tracking-[-0.02em] [&_[data-headlessui-state]>div]:!h-14 [&>div]:!h-14"
          />
          <div className="flex flex-col gap-2">
            <p className="text-[13px] font-medium text-ink">{t('rmb.edit.category')}</p>
            <div className="flex flex-wrap gap-2">
              {options.categories.map((c) => (
                <button
                  key={c.id}
                  type="button"
                  aria-pressed={line.category_id === c.id}
                  onClick={() => editor.patch(line.key, { category_id: c.id })}
                  className={cx('h-11 rounded-full border px-4 text-[15px]', line.category_id === c.id ? 'border-ink bg-ink font-medium text-white' : 'border-border-strong text-ink')}
                >
                  {c.name}
                </button>
              ))}
            </div>
            {err('category_id') && <p className="text-[12px] text-negative">{err('category_id')}</p>}
          </div>
          <TextField label={t('rmb.edit.description')} placeholder={t('rmb.edit.description.placeholder')} value={line.description} onChange={(e) => editor.patch(line.key, { description: e.target.value })} error={err('description')} />
          <DateInput label={t('rmb.edit.date')} value={line.date} max={today()} onChange={(v) => editor.patch(line.key, { date: v })} error={err('date')} />
          {!hasFile &&
            (over ? (
              <p className={cx('text-[13px]', err('attachment_id') ? 'text-negative' : 'text-ink-dim')}>{t('rmb.edit.needReceipt', { amount: formatIDR(options.receipt_required_over) })}</p>
            ) : (
              <TextField label={t('rmb.edit.reason')} value={line.no_receipt_reason} onChange={(e) => editor.patch(line.key, { no_receipt_reason: e.target.value })} error={err('no_receipt_reason')} />
            ))}
        </div>
      </div>
      <footer className="flex shrink-0 gap-3 border-t border-border px-5 pt-3 pb-[max(1rem,env(safe-area-inset-bottom))]">
        <Button className="!h-12 flex-1" variant="secondary" label={hasFile ? t('rmb.edit.retake') : t('rmb.edit.camera')} onClick={() => camera.current?.click()} />
        <Button className="!h-12 flex-1" label={t('rmb.edit.done')} onClick={onClose} />
      </footer>
      <input
        ref={camera}
        type="file"
        accept="image/*"
        capture="environment"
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

export function UploadState({ line, className }: { line: LineForm; className?: string }) {
  const t = useT()
  if (!line.upload) return null
  return (
    <span className={cx('flex items-center gap-1.5 text-[12px]', line.upload === 'failed' ? 'text-warning' : 'text-ink-dim', className)}>
      {line.upload === 'busy' && <Spinner size={12} />}
      {t(line.upload === 'busy' ? 'rmb.edit.uploading' : 'rmb.edit.uploadFailed')}
    </span>
  )
}
