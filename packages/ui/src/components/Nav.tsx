import type { ReactNode } from 'react'
import { cx } from '../lib/cx'

/** Paper Segment. Use inside SegmentedControl. */
export function Segment({ label, active = false, size = 'md', icon, onClick }: { label: ReactNode; active?: boolean; size?: 'md' | 'sm'; icon?: ReactNode; onClick?: () => void }) {
  const md = size === 'md'
  return (
    <button
      type="button"
      role="radio"
      aria-checked={active}
      onClick={onClick}
      className={cx(
        'flex items-center gap-[5px] font-sans whitespace-nowrap transition-colors',
        md ? 'rounded-[6px] px-3 py-[5px] text-[13px]' : 'rounded-[5px] px-2.5 py-[3px] text-[12px]',
        active ? 'bg-surface font-medium text-ink shadow-[var(--shadow-segment)]' : 'text-ink-dim hover:text-ink',
      )}
    >
      {icon}
      {label}
    </button>
  )
}

/** Paper SegmentedControl. Controlled: pass options, value and onChange. */
export function SegmentedControl<V extends string>({
  options,
  value,
  onChange,
  size = 'md',
  className,
  'aria-label': ariaLabel,
}: {
  options: Array<{ value: V; label: ReactNode; icon?: ReactNode }>
  value: V
  onChange: (v: V) => void
  size?: 'md' | 'sm'
  className?: string
  'aria-label'?: string
}) {
  return (
    <div role="radiogroup" aria-label={ariaLabel} className={cx('flex items-center gap-0.5 self-start bg-raised', size === 'md' ? 'rounded-[8px] p-[3px]' : 'rounded-[7px] p-0.5', className)}>
      {options.map((o) => (
        <Segment key={o.value} label={o.label} icon={o.icon} size={size} active={o.value === value} onClick={() => onChange(o.value)} />
      ))}
    </div>
  )
}

/** Paper Tab. Presentational: render inside Tabs, wrap in a link or button. */
export function Tab({ label, active = false, count }: { label: ReactNode; active?: boolean; count?: ReactNode }) {
  return (
    <span className={cx('flex items-baseline gap-1.5 border-b-2 pb-2.5 font-sans', active ? 'border-ink' : 'border-transparent')}>
      <span className={cx('text-[14px] whitespace-nowrap', active ? 'font-medium text-ink' : 'text-ink-dim')}>{label}</span>
      {count !== undefined && count !== '' && <span className="font-mono text-[12px] text-ink-faint">{count}</span>}
    </span>
  )
}

/** Paper Tabs: a row of Tab with a bottom rule. Controlled when given options. */
export function Tabs<V extends string>({
  options,
  value,
  onChange,
  children,
  className,
}: {
  options?: Array<{ value: V; label: ReactNode; count?: ReactNode }>
  value?: V
  onChange?: (v: V) => void
  children?: ReactNode
  className?: string
}) {
  return (
    <div role="tablist" className={cx('flex gap-6 border-b border-border', className)}>
      {options
        ? options.map((o) => (
            <button key={o.value} type="button" role="tab" aria-selected={o.value === value} onClick={() => onChange?.(o.value)} className="-mb-px">
              <Tab label={o.label} count={o.count} active={o.value === value} />
            </button>
          ))
        : children}
    </div>
  )
}

export interface SettingsNavItem {
  key: string
  label: ReactNode
  count?: ReactNode
}

/** Paper SettingsNav: grouped list on the left of Pengaturan. renderItem wraps each row in a link. */
export function SettingsNav({
  groups,
  current,
  renderItem,
  className,
}: {
  groups: Array<{ title: ReactNode; items: SettingsNavItem[] }>
  current: string
  renderItem: (item: SettingsNavItem, row: ReactNode) => ReactNode
  className?: string
}) {
  return (
    <nav className={cx('flex w-[220px] shrink-0 flex-col gap-0.5 border-r border-border px-3 py-6 font-sans', className)}>
      {groups.map((g, gi) => (
        <div key={gi} className="flex flex-col gap-0.5 pb-3">
          <p className="px-2.5 pb-1.5 text-[11px] font-medium tracking-[0.04em] text-ink-faint uppercase">{g.title}</p>
          {g.items.map((it) => {
            const active = it.key === current
            const row = (
              <div className={cx('flex h-8 items-center rounded-[6px] px-2.5 transition-colors', active ? 'bg-raised' : 'hover:bg-raised/60')}>
                <span className={cx('flex-1 truncate text-[14px]', active ? 'font-medium text-ink' : 'text-ink-dim')}>{it.label}</span>
                {it.count !== undefined && it.count !== '' && <span className="text-[12px] text-ink-faint">{it.count}</span>}
              </div>
            )
            return <div key={it.key}>{renderItem(it, row)}</div>
          })}
        </div>
      ))}
    </nav>
  )
}

/** Paper Kbd: a key cap with an optional label. */
export function Kbd({ keyLabel, label }: { keyLabel: ReactNode; label?: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-1.5 font-sans">
      <kbd className="flex h-5 min-w-5 items-center justify-center rounded-[4px] border border-b-2 border-border-strong bg-surface px-[5px] font-mono text-[11px] text-ink-dim">{keyLabel}</kbd>
      {label && <span className="text-[12px] whitespace-nowrap text-ink-faint">{label}</span>}
    </span>
  )
}
