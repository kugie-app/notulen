import { useEffect, useState } from 'react'
import { useQueryClient, type QueryKey } from '@tanstack/react-query'
import { useT } from '@notulen/i18n'
import { Button, Dialog } from '@notulen/ui'
import { isApiError } from '../lib/api'
import { runEach, type BulkResult } from '../lib/bulk'
import { errorMessage } from '../lib/errors'

export interface BulkItem {
  id: string
  number: string
  contact: string
}

export interface BulkJob {
  title: string
  body: string
  confirm: string
  items: BulkItem[]
  run: (item: BulkItem) => Promise<unknown>
}

/** Lists what will be done, does it one by one, then says what worked and what didn't. */
export function BulkDialog({ job, invalidate, onDone, onClose }: { job: BulkJob; invalidate: QueryKey[]; onDone: (ids: string[]) => void; onClose: () => void }) {
  const t = useT()
  const qc = useQueryClient()
  const [at, setAt] = useState(0)
  const [result, setResult] = useState<BulkResult<BulkItem> | null>(null)
  const running = at > 0 && !result
  useEffect(() => {
    if (!running) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [running])
  const start = async () => {
    setAt(1)
    const r = await runEach(job.items, job.run, setAt)
    setResult(r)
    onDone(r.done.map((x) => x.id))
    await Promise.all(invalidate.map((queryKey) => qc.invalidateQueries({ queryKey })))
  }
  const why = (e: unknown) => (isApiError(e) && e.fields.to === 'required' ? t('bulk.noEmail') : errorMessage(e, t))
  const close = () => {
    if (!running) onClose()
  }
  return (
    <Dialog
      open
      onClose={close}
      title={job.title}
      description={result ? t('bulk.result', { done: result.done.length, n: job.items.length }) : job.body}
      footer={
        result ? (
          <Button label={t('common.close')} onClick={onClose} />
        ) : (
          <>
            <Button variant="ghost" label={t('common.cancel')} disabled={running} onClick={close} />
            <Button label={running ? t('bulk.progress', { i: at, n: job.items.length }) : job.confirm} loading={running} onClick={() => void start()} />
          </>
        )
      }
    >
      <ul className="flex max-h-[40vh] flex-col overflow-y-auto text-[13px]">
        {(result ? [...result.failed.map((f) => ({ ...f.item, note: why(f.error) })), ...result.skipped.map((s) => ({ ...s, note: t('bulk.skipped') }))] : job.items.map((x) => ({ ...x, note: '' }))).map((x) => (
          <li key={x.id} className="flex flex-col gap-0.5 border-b border-border py-2 last:border-b-0">
            <span className="flex gap-3">
              <span className="font-mono text-ink-dim">{x.number}</span>
              <span className="min-w-0 truncate text-ink">{x.contact}</span>
            </span>
            {x.note && <span className="text-[12px] text-negative">{x.note}</span>}
          </li>
        ))}
      </ul>
    </Dialog>
  )
}
