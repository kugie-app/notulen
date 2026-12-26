import { useCallback, useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useT } from '@notulen/i18n'
import { useToast } from '@notulen/ui'
import { api, biz, isApiError, newIdempotencyKey } from '../../lib/api'
import { today } from '../../lib/dates'
import { errorMessage, fieldErrors } from '../../lib/errors'
import { blankLine, isBlank, rmbKeys, shrinkPhoto, toInput, type LineForm, type Reimbursement, type ReimbursementForm, type ReimbursementInput } from '../../lib/reimbursements'

export type SaveState = 'idle' | 'saving' | 'saved' | 'failed'

const isEmpty = (l: LineForm) => !l.attachment_id && !l.file && !l.description && !l.amount && !l.category_id && !l.no_receipt_reason

/** Worth trying again without the person changing anything. */
const temporary = (e: unknown) => !isApiError(e) || e.status === 0 || e.status >= 500 || e.code === 'csrf'

/**
 * The state of the reimbursement form. It saves itself shortly after each
 * change, one request at a time, and keeps photos that could not be uploaded
 * until there is a connection again.
 */
export function useEditor({ businessId, id, initial, onCreated }: { businessId: string; id?: string; initial: ReimbursementForm; onCreated: (id: string) => void }) {
  const t = useT()
  const toast = useToast()
  const qc = useQueryClient()
  const [form, setFormState] = useState(initial)
  const formRef = useRef(form)
  const docId = useRef(id)
  const dirty = useRef(false)
  const closed = useRef(false)
  const queue = useRef<Promise<unknown>>(Promise.resolve())
  // A create that got no answer is sent again unchanged, so it can't make a second draft.
  const create = useRef<{ key: string; body: ReimbursementInput } | null>(null)
  const removed = useRef<string[]>([])
  const [save, setSave] = useState<SaveState>(id ? 'saved' : 'idle')
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [submitting, setSubmitting] = useState(false)
  const [previews, setPreviews] = useState<Record<string, string>>({})
  const previewRef = useRef(previews)

  const apply = useCallback((fn: (f: ReimbursementForm) => ReimbursementForm, changed = true) => {
    formRef.current = fn(formRef.current)
    if (changed) {
      dirty.current = true
      // Not "saved" from the first keystroke until the server has it.
      setSave((x) => (x === 'failed' ? x : 'saving'))
    }
    setFormState(formRef.current)
  }, [])

  const accept = useCallback(
    (r: Reimbursement) => {
      if (!docId.current) {
        docId.current = r.id
        onCreated(r.id)
      }
      const dup = new Map(r.lines.map((l) => [l.attachment_id, l.duplicate]))
      apply((f) => ({ ...f, lines: f.lines.map((l) => (l.attachment_id && dup.has(l.attachment_id) ? { ...l, duplicate: dup.get(l.attachment_id) ?? null } : l)) }), false)
      qc.setQueryData(rmbKeys.one(businessId, r.id), r)
      // The files of removed lines, once nothing points at them.
      for (const a of removed.current.splice(0)) void api.delete(biz(businessId, `/attachments/${a}`)).catch(() => undefined)
    },
    [apply, businessId, onCreated, qc],
  )

  const send = useCallback(
    async (submit: boolean): Promise<Reimbursement | null> => {
      if (!submit && !dirty.current) return null
      if (!submit && !docId.current && isBlank(formRef.current)) {
        setSave('idle')
        return null
      }
      setSave('saving')
      dirty.current = false
      try {
        if (!docId.current) {
          create.current ??= { key: newIdempotencyKey(), body: toInput(formRef.current) }
          const { key, body } = create.current
          if (JSON.stringify(body) !== JSON.stringify(toInput(formRef.current))) dirty.current = true
          accept(await api.post<Reimbursement>(biz(businessId, '/reimbursements'), body, { idempotencyKey: key }))
          create.current = null
          if (!submit && !dirty.current) {
            setSave('saved')
            return null
          }
          dirty.current = false
        }
        const r = await api.put<Reimbursement>(biz(businessId, `/reimbursements/${docId.current}`), { ...toInput(formRef.current), submit })
        accept(r)
        setSave(dirty.current ? 'saving' : 'saved')
        return r
      } catch (e) {
        dirty.current = true
        if (!temporary(e)) create.current = null
        setSave('failed')
        throw e
      }
    },
    [accept, businessId],
  )

  /** Runs after the save in progress, so an older save never lands last. */
  const enqueue = useCallback(
    (submit: boolean) => {
      const p = queue.current.then(() => send(submit))
      queue.current = p.catch(() => undefined)
      return p
    },
    [send],
  )

  const autosave = useCallback(async () => {
    if (closed.current) return
    try {
      await enqueue(false)
    } catch (e) {
      if (isApiError(e) && e.isInvalid) setErrors((x) => ({ ...x, ...fieldErrors(e, t) }))
      else if (!temporary(e)) toast.show({ id: 'rmb-save', tone: 'error', title: t('save.failed'), description: errorMessage(e, t) })
    }
  }, [enqueue, t, toast])

  // Save shortly after the last change.
  useEffect(() => {
    if (!dirty.current) return
    const timer = setTimeout(() => void autosave(), 800)
    return () => clearTimeout(timer)
  }, [form, autosave])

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
    [apply],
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
    [apply, businessId, patch, setPreview, t, toast],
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
    [patch, setPreview, upload],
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
    [apply, attach],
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
    [apply, setPreview],
  )

  const pending = form.lines.filter((l) => l.file)
  const failedUploads = pending.filter((l) => l.upload === 'failed').length

  const retry = useCallback(() => {
    for (const l of formRef.current.lines) if (l.file && l.upload === 'failed') void upload(l.key, l.file)
    if (dirty.current) void autosave()
  }, [autosave, upload])

  useEffect(() => {
    window.addEventListener('online', retry)
    return () => window.removeEventListener('online', retry)
  }, [retry])
  const stuck = failedUploads > 0 || save === 'failed'
  useEffect(() => {
    if (!stuck) return
    const timer = setInterval(() => {
      if (navigator.onLine) retry()
    }, 15_000)
    return () => clearInterval(timer)
  }, [stuck, retry])

  // Closing the tab would lose photos and edits that aren't saved yet.
  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (!closed.current && ((dirty.current && !isBlank(formRef.current)) || formRef.current.lines.some((l) => l.file))) e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [])

  // Leaving the page saves the last edit right away.
  const flush = useRef(autosave)
  useEffect(() => {
    flush.current = autosave
  })
  useEffect(
    () => () => {
      if (dirty.current) void flush.current().then(() => qc.invalidateQueries({ queryKey: rmbKeys.all(businessId) }))
      else void qc.invalidateQueries({ queryKey: rmbKeys.all(businessId) })
    },
    [businessId, qc],
  )
  useEffect(() => () => Object.values(previewRef.current).forEach((u) => URL.revokeObjectURL(u)), [])

  /** Sends the request for approval. Returns it, or null when something needs fixing. */
  const submit = async (): Promise<Reimbursement | null> => {
    if (submitting) return null
    // Lines nobody touched are not receipts.
    if (formRef.current.lines.length > 1 && formRef.current.lines.some(isEmpty)) apply((f) => ({ ...f, lines: f.lines.filter((l) => !isEmpty(l)) }))
    if (!docId.current && isBlank(formRef.current)) {
      setErrors({ title: t('error.required'), lines: t('rmb.edit.empty') })
      return null
    }
    setSubmitting(true)
    setErrors({})
    try {
      const r = await enqueue(true)
      closed.current = true
      return r
    } catch (e) {
      if (isApiError(e) && e.isInvalid) {
        setErrors(fieldErrors(e, t))
        void autosave() // the rejected request saved nothing
      } else toast.show({ id: 'rmb-save', tone: 'error', title: t('save.failed'), description: errorMessage(e, t) })
      return null
    } finally {
      setSubmitting(false)
    }
  }

  /** Deletes the draft and its files. */
  const discard = async () => {
    closed.current = true
    dirty.current = false
    await queue.current
    try {
      if (docId.current) {
        for (const l of formRef.current.lines) if (l.attachment_id) await api.delete(biz(businessId, `/attachments/${l.attachment_id}`)).catch(() => undefined)
        await api.delete(biz(businessId, `/reimbursements/${docId.current}`))
      }
      dirty.current = false
      return true
    } catch (e) {
      closed.current = false
      toast.show({ tone: 'error', title: t('save.failed'), description: errorMessage(e, t) })
      return false
    }
  }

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
      setErrors((e) => Object.fromEntries(Object.entries(e).filter(([k]) => !(k in p))))
    },
    patch,
    attach,
    addFiles,
    addLine,
    removeLine,
    retry,
    submit,
    discard,
  }
}

export type Editor = ReturnType<typeof useEditor>
