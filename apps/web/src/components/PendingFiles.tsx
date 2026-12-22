import { useRef } from 'react'
import { useT, type TFunction } from '@notulen/i18n'
import { Button, Card, type ToastApi } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { errorMessage } from '../lib/errors'

/** Files chosen for a document that has not been saved yet. Send them with uploadFiles after saving. */
export function PendingFiles({ files, onChange }: { files: File[]; onChange: (f: File[]) => void }) {
  const t = useT()
  const input = useRef<HTMLInputElement>(null)
  return (
    <Card title={t('sales.attachments')} meta={<Button size="sm" variant="ghost" label={t('sales.attachments.add')} onClick={() => input.current?.click()} />}>
      <input
        ref={input}
        type="file"
        multiple
        className="hidden"
        aria-label={t('sales.attachments.add')}
        onChange={(e) => {
          onChange([...files, ...Array.from(e.target.files ?? [])])
          e.target.value = ''
        }}
      />
      {files.length === 0 ? (
        <p className="px-5 py-3 text-[13px] text-ink-faint">{t('form.files.help')}</p>
      ) : (
        files.map((f, i) => (
          <div key={i} className="flex items-center gap-3 border-b border-border px-5 py-2.5 text-[13px] last:border-b-0">
            <span className="min-w-0 flex-1 truncate font-mono text-ink">{f.name}</span>
            <button type="button" className="text-[12px] text-ink-dim hover:text-negative" onClick={() => onChange(files.filter((_, j) => j !== i))}>
              {t('common.delete')}
            </button>
          </div>
        ))
      )}
    </Card>
  )
}

/** Uploads the files to a saved document. The document stays saved when a file fails; a toast names the file. */
export async function uploadFiles(businessId: string, entity: string, entityId: string, files: File[], toast: ToastApi, t: TFunction): Promise<void> {
  for (const f of files) {
    const fd = new FormData()
    fd.append('file', f)
    fd.append('entity', entity)
    fd.append('entity_id', entityId)
    try {
      await api.post(biz(businessId, '/attachments'), fd)
    } catch (e) {
      toast.show({ tone: 'error', title: t('form.files.failed', { name: f.name }), description: errorMessage(e, t) })
    }
  }
}
