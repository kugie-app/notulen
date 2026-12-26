import { useCallback, useEffect, useRef, useState } from 'react'
import { useT } from '@notulen/i18n'
import { useToast } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { temporary, useAutosave, useRetry } from '../../lib/autosave'
import { today } from '../../lib/dates'
import { errorMessage } from '../../lib/errors'
import { blankLine, isBlank, rmbKeys, shrinkPhoto, toInput, type LineForm, type Reimbursement, type ReimbursementForm } from '../../lib/reimbursements'

const isEmpty = (l: LineForm) => !l.attachment_id && !l.file && !l.description && !l.amount && !l.category_id && !l.no_receipt_reason

/**
 * The state of the reimbursement form. It saves itself, and keeps photos that
 * could not be uploaded until there is a connection again.
 */
export function useEditor({ businessId, id, initial, onCreated }: { businessId: string; id?: string; initial: ReimbursementForm; onCreated: (id: string) => void }) {
  const t = useT()
  const toast = useToast()
  const removed = useRef<string[]>([])
  const auto = useAutosave<ReimbursementForm, Reimbursement>({
    businessId,
    path: '/reimbursements',
    id,
    initial,
    toInput,
    isBlank,
    listKey: rmbKeys.all(businessId),
    oneKey: (docId) => rmbKeys.one(businessId, docId),
    onCreated,
    onSaved: (r) => {
      const dup = new Map(r.lines.map((l) => [l.attachment_id, l.duplicate]))
      auto.apply((f) => ({ ...f, lines: f.lines.map((l) => (l.attachment_id && dup.has(l.attachment_id) ? { ...l, duplicate: dup.get(l.attachment_id) ?? null } : l)) }), false)
      // The files of removed lines, once nothing points at them.
      for (const a of removed.current.splice(0)) void api.delete(biz(businessId, `/attachments/${a}`)).catch(() => undefined)
    },
  })
  const { form, formRef, apply, save, errors, setErrors, submitting, closed } = auto
  const [previews, setPreviews] = useState<Record<string, string>>({})
  const previewRef = useRef(previews)

  // ---- receipts ----

  const patch = useCallback(
    (key: string, p: Partial<LineForm>) => {
      apply((f) => ({ ...f, lines: f.lines.map((l) => (l.key === key ? { ...l, ...p } : l)) }))
      const i = formRef.current.lines.findIndex((l) => l.key === key)
      setErrors((e) => {
        const next = { ...e }
        for (const k of Object.keys(p)) delete next[`lines.${i}.${k}`]
        // A receipt makes the reason unnecessary and the other way round.
        if ('no_receipt_reason' in p || 'attachment_id' in p || 'amount' in p) {
          delete next[`lines.${i}.attachment_id`]
          delete next[`lines.${i}.no_receipt_reason`]
        }
        return next
      })
    },
    [apply, formRef, setErrors],
  )

  const setPreview = useCallback((key: string, url: string | null) => {
    const old = previewRef.current[key]
    if (old) URL.revokeObjectURL(old)
    const next = { ...previewRef.current }
    if (url) next[key] = url
    else delete next[key]
    previewRef.current = next
    setPreviews(next)
  }, [])

  const upload = useCallback(
    async (key: string, original: File) => {
      apply((f) => ({ ...f, lines: f.lines.map((l) => (l.key === key ? { ...l, file: original, upload: 'busy', file_name: original.name, content_type: original.type } : l)) }), false)
      try {
        const file = await shrinkPhoto(original)
        const fd = new FormData()
        fd.append('file', file)
        fd.append('entity', 'reimbursement')
        const a = await api.post<{ id: string; file_name: string; content_type: string }>(biz(businessId, '/attachments'), fd)
        const line = formRef.current.lines.find((l) => l.key === key)
        if (!line || line.file !== original) {
          // Removed or photographed again while it was uploading.
          void api.delete(biz(businessId, `/attachments/${a.id}`)).catch(() => undefined)
          return
        }
        patch(key, { attachment_id: a.id, file_name: a.file_name, content_type: a.content_type, file: undefined, upload: undefined, no_receipt_reason: '' })
      } catch (e) {
        if (formRef.current.lines.find((l) => l.key === key)?.file !== original) return
        const keep = temporary(e)
        apply((f) => ({ ...f, lines: f.lines.map((l) => (l.key === key ? { ...l, upload: keep ? 'failed' : undefined, file: keep ? original : undefined, file_name: keep ? l.file_name : '', content_type: keep ? l.content_type : '' } : l)) }), false)
        if (!keep) {
          setPreview(key, null)
          toast.show({ tone: 'error', title: original.name, description: errorMessage(e, t) })
        }
      }
    },
    [apply, businessId, formRef, patch, setPreview, t, toast],
  )

  const attach = useCallback(
    (key: string, file: File) => {
      const old = formRef.current.lines.find((l) => l.key === key)?.attachment_id
      if (old) {
        removed.current.push(old)
        patch(key, { attachment_id: null, duplicate: null })
      }
      setPreview(key, file.type.startsWith('image/') ? URL.createObjectURL(file) : null)
      void upload(key, file)
    },
    [formRef, patch, setPreview, upload],
  )

  /** One line per file, using an untouched line first. Returns the key of the first. */
  const addFiles = useCallback(
    (files: File[]): string | undefined => {
      let first: string | undefined
      for (const file of files) {
        let line = formRef.current.lines.find(isEmpty)
        if (!line) {
          line = blankLine({ date: today() })
          const added = line
          apply((f) => ({ ...f, lines: [...f.lines, added] }), false)
        }
        first ??= line.key
        attach(line.key, file)
      }
      return first
    },
    [apply, attach, formRef],
  )

  const addLine = useCallback((): string => {
    const line = blankLine({ date: today() })
    apply((f) => ({ ...f, lines: [...f.lines, line] }), false)
    return line.key
  }, [apply])

  const removeLine = useCallback(
    (key: string) => {
      const line = formRef.current.lines.find((l) => l.key === key)
      if (!line) return
      if (line.attachment_id) removed.current.push(line.attachment_id)
      setPreview(key, null)
      setErrors({})
      apply((f) => ({ ...f, lines: f.lines.filter((l) => l.key !== key) }))
    },
    [apply, formRef, setErrors, setPreview],
  )

  const pending = form.lines.filter((l) => l.file)
  const failedUploads = pending.filter((l) => l.upload === 'failed').length

  const retryUploads = useCallback(() => {
    for (const l of formRef.current.lines) if (l.file && l.upload === 'failed') void upload(l.key, l.file)
  }, [formRef, upload])
  useRetry(failedUploads > 0, retryUploads)

  // Closing the tab would lose photos that aren't uploaded yet.
  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (!closed.current && formRef.current.lines.some((l) => l.file)) e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [closed, formRef])

  useEffect(() => () => Object.values(previewRef.current).forEach((u) => URL.revokeObjectURL(u)), [])

  /** Sends the request for approval. Returns it, or null when something needs fixing. */
  const submit = () => {
    // Lines nobody touched are not receipts.
    if (formRef.current.lines.length > 1 && formRef.current.lines.some(isEmpty)) apply((f) => ({ ...f, lines: f.lines.filter((l) => !isEmpty(l)) }))
    return auto.submit({ title: t('error.required'), lines: t('rmb.edit.empty') })
  }

  /** Deletes the draft and its files. */
  const discard = () => auto.discard(formRef.current.lines.flatMap((l) => l.attachment_id ?? []))

  return {
    form,
    save,
    errors,
    submitting,
    previews,
    uploading: pending.some((l) => l.upload === 'busy'),
    failedUploads,
    set: (p: Partial<Pick<ReimbursementForm, 'title' | 'department_id'>>) => {
      apply((f) => ({ ...f, ...p }))
      auto.clearErrors(Object.keys(p))
    },
    patch,
    attach,
    addFiles,
    addLine,
    removeLine,
    retry: () => {
      retryUploads()
      auto.retry()
    },
    submit,
    discard,
  }
}

export type Editor = ReturnType<typeof useEditor>
