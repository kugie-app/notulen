import { cx } from '../lib/cx'

/** Small circular spinner that inherits the text colour. */
export function Spinner({ size = 16, className, label }: { size?: number; className?: string; label?: string }) {
  return (
    <svg
      role={label ? 'status' : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      width={size}
      height={size}
      viewBox="0 0 16 16"
      fill="none"
      className={cx('shrink-0 animate-spin', className)}
    >
      <circle cx="8" cy="8" r="6" stroke="currentColor" strokeOpacity="0.2" strokeWidth="2" />
      <path d="M14 8a6 6 0 00-6-6" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
    </svg>
  )
}

/** Centred spinner for a loading page or panel. */
export function PageSpinner({ label }: { label?: string }) {
  return (
    <div className="flex flex-1 items-center justify-center py-16 text-ink-faint">
      <Spinner size={20} label={label} />
    </div>
  )
}
