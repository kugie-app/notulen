import { useMutation, useQueryClient, type QueryKey } from '@tanstack/react-query'
import { useCallback, useMemo, useRef } from 'react'
import { useT, type MessageKey } from '@notulen/i18n'
import { useToast } from '@notulen/ui'
import { isApiError, newIdempotencyKey } from './api'
import { errorMessage, fieldErrors } from './errors'

export interface SaveContext {
  /** Same key for the first try and every retry, so the server never applies a save twice. */
  idempotencyKey: string
}

export interface UseSaveOptions<V, D> {
  /** Calls the API. Pass ctx.idempotencyKey to api.post. */
  mutationFn: (vars: V, ctx: SaveContext) => Promise<D>
  /** Optimistic update: patch cached data before the request; rolled back if it fails. */
  optimistic?: { queryKey: (vars: V) => QueryKey; update: (old: unknown, vars: V) => unknown }
  /** Queries to refetch after the save, whether it worked or not. */
  invalidate?: (vars: V, data?: D) => QueryKey[]
  /** Message for the success toast. Omit for no toast. */
  success?: MessageKey | ((data: D, vars: V) => string)
  /** Title of the failure toast. Default "Not saved". */
  failureTitle?: MessageKey
  /**
   * The form shows field errors itself: a 422 "invalid" error does not
   * raise a toast (it is visible on the fields). Default true.
   */
  inlineFieldErrors?: boolean
  /** Error codes the screen shows itself (e.g. invalid_credentials): no toast for these. */
  quietCodes?: string[]
  onSuccess?: (data: D, vars: V) => void
}

interface Input<V> {
  vars: V
  key: string
}

/**
 * The mutation pattern for every write. A save is never lost silently:
 * - optimistic cache update, rolled back on failure;
 * - on failure a toast stays open (errors never auto-close) with Retry,
 *   which re-sends the same request with the same Idempotency-Key;
 * - validation errors come back as fieldErrors for the form to show.
 */
export function useSave<V = void, D = unknown>(opts: UseSaveOptions<V, D>) {
  const qc = useQueryClient()
  const toast = useToast()
  const t = useT()
  const optsRef = useRef(opts)
  optsRef.current = opts
  const runRef = useRef<(input: Input<V>) => Promise<D>>(null!)

  const m = useMutation<D, unknown, Input<V>, { snapshot?: [QueryKey, unknown] }>({
    mutationFn: ({ vars, key }) => optsRef.current.mutationFn(vars, { idempotencyKey: key }),
    onMutate: async ({ vars }) => {
      const o = optsRef.current.optimistic
      if (!o) return {}
      const queryKey = o.queryKey(vars)
      await qc.cancelQueries({ queryKey })
      const prev = qc.getQueryData(queryKey)
      qc.setQueryData(queryKey, (old: unknown) => o.update(old, vars))
      return { snapshot: [queryKey, prev] }
    },
    onError: (err, input, ctx) => {
      if (ctx?.snapshot) qc.setQueryData(ctx.snapshot[0], ctx.snapshot[1])
      const o = optsRef.current
      const invalid = isApiError(err) && err.isInvalid
      if (invalid && (o.inlineFieldErrors ?? true)) return
      if (isApiError(err) && o.quietCodes?.includes(err.code)) return
      // Retrying cannot fix a client error (validation, permission, conflict).
      const retryable = !isApiError(err) || err.status === 0 || err.status >= 500 || err.code === 'csrf'
      toast.show({
        id: `save-${input.key}`,
        tone: 'error',
        title: t(o.failureTitle ?? 'save.failed'),
        description: errorMessage(err, t),
        onRetry: retryable ? () => runRef.current(input) : undefined,
      })
    },
    onSuccess: (data, { vars, key }) => {
      const o = optsRef.current
      toast.dismiss(`save-${key}`)
      if (o.success) toast.show({ tone: 'success', title: typeof o.success === 'function' ? o.success(data, vars) : t(o.success) })
      o.onSuccess?.(data, vars)
    },
    onSettled: (data, _err, { vars }) => {
      const keys = optsRef.current.invalidate?.(vars, data) ?? []
      return Promise.all(keys.map((queryKey) => qc.invalidateQueries({ queryKey })))
    },
  })
  runRef.current = m.mutateAsync

  const mutate = useCallback((vars: V) => m.mutate({ vars, key: newIdempotencyKey() }), [m])
  const mutateAsync = useCallback((vars: V) => m.mutateAsync({ vars, key: newIdempotencyKey() }), [m])
  const errors = useMemo(() => fieldErrors(m.error, t), [m.error, t])
  return {
    mutate,
    mutateAsync,
    isPending: m.isPending,
    isSuccess: m.isSuccess,
    error: m.error,
    /** Field → translated message, from a 422 response. */
    fieldErrors: errors,
    reset: m.reset,
  }
}
