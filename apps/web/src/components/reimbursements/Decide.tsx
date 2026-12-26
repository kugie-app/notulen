import { useEffect, useRef, useState } from 'react'
import { useT, type MessageKey } from '@notulen/i18n'
import { Button, cx, Dialog, formatIDR, Textarea } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { useKeys } from '../../lib/keys'
import { useSave } from '../../lib/mutation'
import { firstName, rmbChanged, waitingStep, type Reimbursement } from '../../lib/reimbursements'

type Decision = 'approve' | 'return' | 'reject'
const REASONS: MessageKey[] = ['approvals.reason.blurry', 'approvals.reason.amount', 'approvals.reason.category', 'approvals.reason.missing']
const done: Record<Decision, MessageKey> = { approve: 'approvals.approved', return: 'approvals.returned', reject: 'approvals.rejected' }

/** Approve, return or reject the step that waits for this member. Keys: A, R, X. */
export function DecideBar({ businessId, r, onDone, className }: { businessId: string; r: Reimbursement; onDone?: (r: Reimbursement) => void; className?: string }) {
  const t = useT()
  const [asking, setAsking] = useState<Exclude<Decision, 'approve'> | null>(null)
  const step = waitingStep(r)
  const decide = useSave({
    mutationFn: (v: { decision: Decision; note: string }, ctx) => api.post<Reimbursement>(biz(businessId, `/reimbursements/${r.id}/${v.decision}`), { step_id: step?.id, note: v.note }, { idempotencyKey: ctx.idempotencyKey }),
    invalidate: () => rmbChanged(businessId),
    success: (_d, v) => t(done[v.decision], { title: r.title }),
    onSuccess: (d) => {
      setAsking(null)
      onDone?.(d)
    },
  })
  const approve = () => {
    if (!decide.isPending) decide.mutate({ decision: 'approve', note: '' })
  }
  useKeys({ a: approve, r: () => setAsking('return'), x: () => setAsking('reject') }, r.can.decide)
  if (!r.can.decide) return null
  return (
    <div className={cx('flex items-center gap-2 border-t border-border bg-surface px-5 py-3.5 pb-[max(0.875rem,env(safe-area-inset-bottom))] md:px-8', className)}>
      <Button variant="ghost" label={t('approvals.reject')} shortcut="X" disabled={decide.isPending} onClick={() => setAsking('reject')} className="mr-auto -ml-3 [&>span:last-child]:max-md:hidden" />
      <Button variant="secondary" shortcut="R" disabled={decide.isPending} onClick={() => setAsking('return')} label={t('approvals.return')} />
      <Button shortcut="A" loading={decide.isPending && !asking} onClick={approve} label={t('approvals.approve', { amount: formatIDR(r.total) })} />
      {asking && <ReasonDialog key={asking} kind={asking} name={firstName(r.user_name)} busy={decide.isPending} error={decide.fieldErrors.note} onClose={() => setAsking(null)} onSubmit={(note) => decide.mutate({ decision: asking, note })} />}
    </div>
  )
}

/** Asks what is wrong. 1 to 4 pick a common reason, ⌘↵ sends. */
function ReasonDialog({ kind, name, busy, error, onClose, onSubmit }: { kind: 'return' | 'reject'; name: string; busy: boolean; error?: string; onClose: () => void; onSubmit: (note: string) => void }) {
  const t = useT()
  const [note, setNote] = useState('')
  const box = useRef<HTMLTextAreaElement>(null)
  const pick = (k: MessageKey) => {
    const text = t(k)
    setNote((n) => (n.includes(text) ? n : [n.trim(), text].filter(Boolean).join('. ')))
    box.current?.focus()
  }
  const ready = note.trim() !== '' && !busy
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
        e.preventDefault()
        if (ready) onSubmit(note.trim())
        return
      }
      if (kind !== 'return' || e.metaKey || e.ctrlKey || e.altKey || e.target instanceof HTMLTextAreaElement) return
      const reason = REASONS[Number(e.key) - 1]
      if (!reason) return
      e.preventDefault()
      pick(reason)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })
  return (
    <Dialog
      open
      onClose={onClose}
      title={t(`approvals.${kind}.title`, { name })}
      description={t(`approvals.${kind}.body`, { name })}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button variant={kind === 'reject' ? 'danger' : 'primary'} label={t(`approvals.${kind}.submit`, { name })} loading={busy} disabled={!ready} onClick={() => onSubmit(note.trim())} />
        </>
      }
    >
      {kind === 'return' && (
        <div className="flex flex-wrap gap-2">
          {REASONS.map((k, i) => (
            <button key={k} type="button" data-autofocus={i === 0 || undefined} onClick={() => pick(k)} className="flex h-8 items-center gap-2 rounded-full border border-border-strong px-3 text-[13px] text-ink hover:bg-canvas">
              {t(k)}
              <span aria-hidden className="font-mono text-[11px] text-ink-faint max-md:hidden">
                {i + 1}
              </span>
            </button>
          ))}
        </div>
      )}
      <Textarea ref={box} data-autofocus={kind === 'reject' || undefined} aria-label={t('approvals.reason.placeholder')} placeholder={t('approvals.reason.placeholder')} maxLength={1000} value={note} onChange={(e) => setNote(e.target.value)} error={error} />
    </Dialog>
  )
}
