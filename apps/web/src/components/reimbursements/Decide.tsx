import { useEffect, useRef, useState } from 'react'
import { useT, type MessageKey } from '@notulen/i18n'
import { Button, cx, Dialog, formatIDR, Textarea } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { useKeys } from '../../lib/keys'
import { useSave } from '../../lib/mutation'
import { requestPath, requestsChanged, type RequestDoc } from '../../lib/approvals'
import { firstName, waitingStep } from '../../lib/reimbursements'

type Decision = 'approve' | 'return' | 'reject'
const REASONS: Record<RequestDoc['kind'], MessageKey[]> = {
  reimbursement: ['approvals.reason.blurry', 'approvals.reason.amount', 'approvals.reason.category', 'approvals.reason.missing'],
  purchase: ['prq.reason.quote', 'prq.reason.price', 'prq.reason.unclear', 'approvals.reason.category'],
}
const done: Record<Decision, MessageKey> = { approve: 'approvals.approved', return: 'approvals.returned', reject: 'approvals.rejected' }

/** Approve, return or reject the step that waits for this member. Keys: A, R, X. */
export function DecideBar({ businessId, doc, onDone, className }: { businessId: string; doc: RequestDoc; onDone?: () => void; className?: string }) {
  const t = useT()
  const { kind, r } = doc
  const [asking, setAsking] = useState<Exclude<Decision, 'approve'> | null>(null)
  const step = waitingStep(r)
  const decide = useSave({
    mutationFn: (v: { decision: Decision; note: string }, ctx) => api.post(biz(businessId, `${requestPath[kind]}/${r.id}/${v.decision}`), { step_id: step?.id, note: v.note }, { idempotencyKey: ctx.idempotencyKey }),
    invalidate: () => requestsChanged(businessId),
    success: (_d, v) => t(done[v.decision], { title: r.title }),
    onSuccess: () => {
      setAsking(null)
      onDone?.()
    },
  })
  const approve = () => {
    if (!decide.isPending) decide.mutate({ decision: 'approve', note: '' })
  }
  useKeys({ a: approve, r: () => setAsking('return'), x: () => setAsking('reject') }, r.can.decide)
  if (!r.can.decide) return null
  // Over budget, and an owner still has to agree after this member.
  const passesOn = r.budget?.some((b) => b.over) && r.steps.some((s) => s.status === 'pending' && s.kind === 'owner')
  return (
    <div className={cx('flex items-center gap-2 border-t border-border bg-surface px-5 py-3.5 max-md:flex-wrap max-md:[&_button>span[aria-hidden]]:hidden pb-[max(0.875rem,env(safe-area-inset-bottom))] md:px-8', className)}>
      <Button variant="ghost" label={t('approvals.reject')} shortcut="X" disabled={decide.isPending} onClick={() => setAsking('reject')} className="mr-auto -ml-3 max-md:mx-0 max-md:flex-1" />
      <Button variant="secondary" shortcut="R" disabled={decide.isPending} onClick={() => setAsking('return')} className="max-md:flex-1" label={t('approvals.return')} />
      {/* On phones a large amount needs the full width. */}
      <Button shortcut="A" className="max-md:order-first max-md:basis-full" loading={decide.isPending && !asking} onClick={approve} label={passesOn ? t('approvals.approveOn') : t('approvals.approve', { amount: formatIDR(r.total) })} />
      {asking && <ReasonDialog key={asking} kind={asking} reasons={REASONS[kind]} name={firstName(r.user_name)} busy={decide.isPending} error={decide.fieldErrors.note} onClose={() => setAsking(null)} onSubmit={(note) => decide.mutate({ decision: asking, note })} />}
    </div>
  )
}

/** Asks what is wrong. 1 to 4 pick a common reason, ⌘↵ sends. */
function ReasonDialog({ kind, reasons, name, busy, error, onClose, onSubmit }: { kind: 'return' | 'reject'; reasons: MessageKey[]; name: string; busy: boolean; error?: string; onClose: () => void; onSubmit: (note: string) => void }) {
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
      const reason = reasons[Number(e.key) - 1]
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
          {reasons.map((k, i) => (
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
