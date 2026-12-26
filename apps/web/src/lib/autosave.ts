import { useCallback, useEffect, useRef, useState } from 'react'
import { useQueryClient, type QueryKey } from '@tanstack/react-query'
import { useT } from '@notulen/i18n'
import { useToast } from '@notulen/ui'
import { api, biz, isApiError, newIdempotencyKey } from './api'
import { errorMessage, fieldErrors } from './errors'

export type SaveState = 'idle' | 'saving' | 'saved' | 'failed'

/** Worth trying again without the person changing anything. */
export const temporary = (e: unknown) => !isApiError(e) || e.status === 0 || e.status >= 500 || e.code === 'csrf'

interface Options<F, D> {
  businessId: string
  /** e.g. '/reimbursements': POST creates, PUT /{id} replaces, with submit: true to send */
  path: string
  id?: string
  initial: F
  toInput: (f: F) => object
  /** Nothing worth saving yet: opening the form must not leave an empty draft behind. */
  isBlank: (f: F) => boolean
  listKey: QueryKey
  oneKey: (id: string) => QueryKey
  onCreated: (id: string) => void
  onSaved?: (doc: D) => void
}

/**
 * A form that saves itself shortly after each change, one request at a time,
 * and keeps trying when there is no connection. submit() sends the document
 * for approval in the same queue, so an older save never lands last.
 */
export function useAutosave<F, D extends { id: string }>(options: Options<F, D>) {
  const t = useT()
  const toast = useToast()
  const qc = useQueryClient()
  const opts = useRef(options)
  useEffect(() => {
    opts.current = options
  })
  const { id, initial } = options
  const [form, setFormState] = useState(initial)
  const formRef = useRef(form)
  const docId = useRef(id)
  const dirty = useRef(false)
  const closed = useRef(false)
  const queue = useRef<Promise<unknown>>(Promise.resolve())
  // A create that got no answer is sent again unchanged, so it can't make a second draft.
  const create = useRef<{ key: string; body: object } | null>(null)
  const [save, setSave] = useState<SaveState>(id ? 'saved' : 'idle')
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [submitting, setSubmitting] = useState(false)

  const apply = useCallback((fn: (f: F) => F, changed = true) => {
    formRef.current = fn(formRef.current)
    if (changed) {
      dirty.current = true
      // Not "saved" from the first keystroke until the server has it.
      setSave((x) => (x === 'failed' ? x : 'saving'))
    }
    setFormState(formRef.current)
  }, [])

  const accept = useCallback(
    (d: D) => {
      if (!docId.current) {
        docId.current = d.id
        opts.current.onCreated(d.id)
      }
      qc.setQueryData(opts.current.oneKey(d.id), d)
      opts.current.onSaved?.(d)
    },
    [qc],
  )

  const send = useCallback(
    async (submit: boolean): Promise<D | null> => {
      const { businessId, path, toInput, isBlank } = opts.current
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
          accept(await api.post<D>(biz(businessId, path), body, { idempotencyKey: key }))
          create.current = null
          if (!submit && !dirty.current) {
            setSave('saved')
            return null
          }
          dirty.current = false
        }
        const d = await api.put<D>(biz(businessId, `${path}/${docId.current}`), { ...toInput(formRef.current), submit })
        accept(d)
        setSave(dirty.current ? 'saving' : 'saved')
        return d
      } catch (e) {
        dirty.current = true
        if (!temporary(e)) create.current = null
        setSave('failed')
        throw e
      }
    },
    [accept],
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
      else if (!temporary(e)) toast.show({ id: 'autosave', tone: 'error', title: t('save.failed'), description: errorMessage(e, t) })
    }
  }, [enqueue, t, toast])

  // Save shortly after the last change.
  useEffect(() => {
    if (!dirty.current) return
    const timer = setTimeout(() => void autosave(), 800)
    return () => clearTimeout(timer)
  }, [form, autosave])

  const retry = useCallback(() => {
    if (dirty.current) void autosave()
  }, [autosave])
  useRetry(save === 'failed', retry)

  // Closing the tab would lose edits that aren't saved yet.
  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (!closed.current && dirty.current && !opts.current.isBlank(formRef.current)) e.preventDefault()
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
      const refresh = () => qc.invalidateQueries({ queryKey: opts.current.listKey })
      if (dirty.current) void flush.current().then(refresh)
      else void refresh()
    },
    [qc],
  )

  /** Sends the document for approval. blank says what is missing when nothing was typed. Null when something needs fixing. */
  const submit = async (blank: Record<string, string>): Promise<D | null> => {
    if (submitting) return null
    if (!docId.current && opts.current.isBlank(formRef.current)) {
      setErrors(blank)
      return null
    }
    setSubmitting(true)
    setErrors({})
    try {
      const d = await enqueue(true)
      closed.current = true
      return d
    } catch (e) {
      if (isApiError(e) && e.isInvalid) {
        setErrors(fieldErrors(e, t))
        void autosave() // the rejected request saved nothing
      } else toast.show({ id: 'autosave', tone: 'error', title: t('save.failed'), description: errorMessage(e, t) })
      return null
    } finally {
      setSubmitting(false)
    }
  }

  /** Deletes the draft, after removing its files. */
  const discard = async (files: string[]): Promise<boolean> => {
    const { businessId, path } = opts.current
    closed.current = true
    dirty.current = false
    await queue.current
    try {
      if (docId.current) {
        for (const f of files) await api.delete(biz(businessId, `/attachments/${f}`)).catch(() => undefined)
        await api.delete(biz(businessId, `${path}/${docId.current}`))
      }
      dirty.current = false
      return true
    } catch (e) {
      closed.current = false
      toast.show({ tone: 'error', title: t('save.failed'), description: errorMessage(e, t) })
      return false
    }
  }

  /** Forgets the errors of these fields. */
  const clearErrors = useCallback((fields: string[]) => setErrors((e) => Object.fromEntries(Object.entries(e).filter(([k]) => !fields.includes(k)))), [])

  return { form, formRef, apply, save, errors, setErrors, clearErrors, submitting, submit, discard, retry, closed }
}

/** Calls retry when the connection is back, and every 15 seconds while something is stuck. */
export function useRetry(stuck: boolean, retry: () => void) {
  useEffect(() => {
    if (!stuck) return
    window.addEventListener('online', retry)
    const timer = setInterval(() => {
      if (navigator.onLine) retry()
    }, 15_000)
    return () => {
      window.removeEventListener('online', retry)
      clearInterval(timer)
    }
  }, [stuck, retry])
}
