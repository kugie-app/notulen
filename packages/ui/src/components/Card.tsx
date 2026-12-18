import type { ReactNode } from 'react'
import { cx } from '../lib/cx'

/** Paper Card: title row with optional meta on the right, then a body. */
export function Card({
  title,
  meta,
  padded = false,
  children,
  className,
  bodyClassName,
}: {
  title?: ReactNode
  /** Small text or a link on the right of the header */
  meta?: ReactNode
  /** Padding around the body. Off for lists and tables that run edge to edge */
  padded?: boolean
  children?: ReactNode
  className?: string
  bodyClassName?: string
}) {
  return (
    <section className={cx('flex flex-col rounded-[10px] border border-border bg-surface font-sans', className)}>
      {(title !== undefined || meta !== undefined) && (
        <div className="flex items-center justify-between px-5 py-4">
          <h2 className="text-[14px] font-semibold text-ink">{title}</h2>
          {meta !== undefined && meta !== '' && <div className="text-[13px] text-ink-faint">{meta}</div>}
        </div>
      )}
      <div className={cx('flex flex-col', padded ? 'gap-3.5 px-5 pb-5' : 'border-t border-border', bodyClassName)}>{children}</div>
    </section>
  )
}

/** Paper ActionItem: a row in the "Perlu tindakan" card. */
export function ActionItem({
  title,
  detail,
  action,
  onAction,
  tone = 'negative',
  last = false,
}: {
  title: ReactNode
  detail?: ReactNode
  action?: ReactNode
  onAction?: () => void
  tone?: 'carbon' | 'negative' | 'warning' | 'neutral'
  last?: boolean
}) {
  const detailColor = { carbon: 'text-ink-faint', negative: 'text-negative', warning: 'text-warning', neutral: 'text-ink-faint' }[tone]
  return (
    <div className={cx('flex items-center gap-3 px-5 py-3.5 font-sans', !last && 'border-b border-border')}>
      <div className="flex flex-1 flex-col gap-0.5">
        <p className="text-[14px] text-ink">{title}</p>
        {detail && <p className={cx('text-[12px]', detailColor)}>{detail}</p>}
      </div>
      {action && (
        <button type="button" onClick={onAction} className="text-[13px] font-medium whitespace-nowrap text-carbon hover:underline">
          {action}
        </button>
      )}
    </div>
  )
}

/** Paper EmptyState: quiet centred message with an optional action. */
export function EmptyState({ title, description, action, icon, className }: { title: ReactNode; description?: ReactNode; action?: ReactNode; icon?: ReactNode; className?: string }) {
  return (
    <div className={cx('flex flex-col items-center justify-center gap-2 px-6 py-12 text-center font-sans', className)}>
      {icon && <div className="mb-1 flex size-10 items-center justify-center rounded-[10px] bg-raised">{icon}</div>}
      <p className="text-[14px] font-medium text-ink">{title}</p>
      {description && <p className="max-w-sm text-[13px] leading-[18px] text-ink-dim">{description}</p>}
      {action && <div className="mt-2">{action}</div>}
    </div>
  )
}
