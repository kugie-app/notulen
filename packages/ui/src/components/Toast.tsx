import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { cx } from '../lib/cx'
import { Spinner } from './Spinner'

export type ToastTone = 'info' | 'success' | 'error'

export interface ToastOptions {
  id?: string
  tone?: ToastTone
  title: ReactNode
  description?: ReactNode
  /** Retry button. While it runs the toast shows a spinner; it closes if the retry succeeds. */
  onRetry?: () => Promise<unknown>
  /** Auto close after ms. Errors never auto close: a failed save stays visible until handled. */
  duration?: number
}

interface ToastItem extends ToastOptions {
  id: string
  retrying?: boolean
}

export interface ToastApi {
  show: (t: ToastOptions) => string
  dismiss: (id: string) => void
  /** Number of error toasts still open, e.g. to warn before leaving the page. */
  openErrors: number
}

const ToastContext = createContext<ToastApi | null>(null)

let seq = 0

/** Renders toasts bottom right. Put it once near the root. */
export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([])
  const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>())

  const dismiss = useCallback((id: string) => {
    setItems((xs) => xs.filter((x) => x.id !== id))
    const tm = timers.current.get(id)
    if (tm) clearTimeout(tm)
    timers.current.delete(id)
  }, [])

  const show = useCallback(
    (opts: ToastOptions) => {
      const id = opts.id ?? `toast-${++seq}`
      const tone = opts.tone ?? 'info'
      setItems((xs) => [...xs.filter((x) => x.id !== id), { ...opts, tone, id }])
      const duration = opts.duration ?? (tone === 'error' ? 0 : 4000)
      if (duration > 0) timers.current.set(id, setTimeout(() => dismiss(id), duration))
      return id
    },
    [dismiss],
  )

  const retry = useCallback(
    async (item: ToastItem) => {
      if (!item.onRetry) return
      setItems((xs) => xs.map((x) => (x.id === item.id ? { ...x, retrying: true } : x)))
      try {
        await item.onRetry()
        dismiss(item.id)
      } catch {
        setItems((xs) => xs.map((x) => (x.id === item.id ? { ...x, retrying: false } : x)))
      }
    },
    [dismiss],
  )

  const openErrors = items.filter((x) => x.tone === 'error').length
  const api = useMemo(() => ({ show, dismiss, openErrors }), [show, dismiss, openErrors])
  return (
    <ToastContext.Provider value={api}>
      {children}
      <div aria-live="polite" className="pointer-events-none fixed right-4 bottom-4 z-[60] flex w-[360px] max-w-[calc(100vw-2rem)] flex-col gap-2">
        {items.map((it) => (
          <ToastView key={it.id} item={it} onDismiss={() => dismiss(it.id)} onRetry={() => retry(it)} />
        ))}
      </div>
    </ToastContext.Provider>
  )
}

function ToastView({ item, onDismiss, onRetry }: { item: ToastItem; onDismiss: () => void; onRetry: () => void }) {
  const t = useT()
  const error = item.tone === 'error'
  return (
    <div
      role={error ? 'alert' : 'status'}
      className={cx(
        'pointer-events-auto flex items-start gap-3 rounded-[10px] border bg-surface px-4 py-3 font-sans shadow-[var(--shadow-pop)]',
        error ? 'border-negative/40' : 'border-border',
      )}
    >
      <span className={cx('mt-1.5 size-2 shrink-0 rounded-full', error ? 'bg-negative' : item.tone === 'success' ? 'bg-positive' : 'bg-ink-faint')} />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="text-[13px] font-medium text-ink">{item.title}</p>
        {item.description && <p className="text-[12px] leading-4 text-ink-dim">{item.description}</p>}
        {(item.onRetry || error) && (
          <div className="mt-1.5 flex items-center gap-3">
            {item.onRetry && (
              <button type="button" onClick={onRetry} disabled={item.retrying} className="flex items-center gap-1.5 text-[12px] font-medium text-ink hover:underline">
                {item.retrying && <Spinner size={12} />}
                {t('ui.toast.retry')}
              </button>
            )}
            <button type="button" onClick={onDismiss} className="text-[12px] text-ink-dim hover:underline">
              {t('ui.toast.dismiss')}
            </button>
          </div>
        )}
      </div>
      {!error && (
        <button type="button" onClick={onDismiss} aria-label={t('common.close')} className="text-ink-faint hover:text-ink">
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden>
            <path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
          </svg>
        </button>
      )}
    </div>
  )
}

export function useToast(): ToastApi {
  const v = useContext(ToastContext)
  if (!v) throw new Error('useToast needs <ToastProvider>')
  return v
}
