import { useId, type ReactNode } from 'react'
import { cx } from '../lib/cx'

/** Paper ChangeBadge: arrow in a solid circle plus a percentage. Tone is set separately from direction. */
export function ChangeBadge({ value, direction = 'up', tone = 'positive' }: { value: ReactNode; direction?: 'up' | 'down'; tone?: 'positive' | 'negative' }) {
  const good = tone === 'positive'
  const arrow = direction === 'up' ? 'M4.5 9.5L9.5 4.5M5.5 4.5h4v4' : 'M4.5 4.5L9.5 9.5M9.5 5.5v4h-4'
  return (
    <span className={cx('inline-flex h-6 items-center gap-1.5 self-start rounded-full pr-2 pl-[3px]', good ? 'bg-positive-tint' : 'bg-negative-tint')}>
      <span className={cx('flex size-[18px] items-center justify-center rounded-full', good ? 'bg-positive' : 'bg-negative')}>
        <svg width="14" height="14" viewBox="0 0 14 14" fill="none" aria-hidden>
          <path d={arrow} stroke="#FFFFFF" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </span>
      <span className={cx('font-sans text-[12px] font-semibold whitespace-nowrap', good ? 'text-positive' : 'text-negative')}>{value}</span>
    </span>
  )
}

/** The 72×32 sparkline from Paper's StatCard. */
export function Sparkline({ points, tone = 'neutral' }: { points: number[]; tone?: 'positive' | 'negative' | 'neutral' }) {
  const gid = 'spark-' + useId().replace(/:/g, '')
  if (points.length < 2) return null
  const line = tone === 'neutral' ? '#8B909A' : tone === 'positive' ? '#1E7F4B' : '#C23B2B'
  const w = 72
  const h = 32
  const min = Math.min(...points)
  const max = Math.max(...points)
  const span = max - min || 1
  const xy = points.map((v, i) => [2 + (i * (w - 6)) / Math.max(points.length - 1, 1), 3 + (h - 8) * (1 - (v - min) / span)] as const)
  const d = xy.map((p, i) => (i === 0 ? 'M' : 'L') + p[0].toFixed(1) + ' ' + p[1].toFixed(1)).join(' ')
  const last = xy[xy.length - 1]!
  const area = d + ' L' + last[0].toFixed(1) + ' ' + h + ' L2 ' + h + ' Z'
  return (
    <svg width={w} height={h} viewBox={`0 0 ${w} ${h}`} fill="none" className="shrink-0" aria-hidden>
      <defs>
        <linearGradient id={gid} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor={line} stopOpacity="0.18" />
          <stop offset="1" stopColor={line} stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d={area} fill={`url(#${gid})`} />
      <path d={d} stroke={line} strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
      <circle cx={last[0]} cy={last[1]} r="2.5" fill="#191E27" />
    </svg>
  )
}

/** Paper BreakdownRow: name, detail, amount and a share bar. */
export function BreakdownRow({ name, detail, amount, share }: { name: ReactNode; detail?: ReactNode; amount: ReactNode; share: number }) {
  return (
    <div className="flex flex-col gap-1.5 font-sans">
      <div className="flex items-baseline gap-2">
        <p className="text-[13px] font-medium whitespace-nowrap text-ink">{name}</p>
        <p className="flex-1 truncate text-[12px] text-ink-faint">{detail}</p>
        <p className="font-mono text-[13px] font-medium whitespace-nowrap text-ink">{amount}</p>
      </div>
      <div className="flex h-[3px] rounded-[2px] bg-raised">
        <div className="h-[3px] rounded-[2px] bg-ink" style={{ width: `${Math.max(0, Math.min(100, share))}%` }} />
      </div>
    </div>
  )
}

/** Paper StatCard: icon tile, label, big value, then trend + sparkline or a breakdown. */
export function StatCard({
  label,
  value,
  trend = 'none',
  change,
  upIsGood = true,
  note,
  compare,
  points,
  framed = true,
  view = 'total',
  icon,
  action,
  breakdown,
  loading,
  className,
}: {
  label: ReactNode
  value: ReactNode
  trend?: 'up' | 'down' | 'none'
  change?: ReactNode
  /** Off for debts and costs, where going down is good */
  upIsGood?: boolean
  note?: ReactNode
  compare?: ReactNode
  /** Sparkline values, oldest first. Hidden when empty */
  points?: number[]
  framed?: boolean
  view?: 'total' | 'breakdown'
  icon?: ReactNode
  /** Top right: open arrow, or a toggle */
  action?: ReactNode
  breakdown?: ReactNode
  loading?: boolean
  className?: string
}) {
  const good = trend === 'none' ? true : (trend === 'up') === upIsGood
  return (
    <div className={cx('flex min-w-0 flex-1 basis-0 flex-col gap-5 bg-surface p-6 font-sans', framed && 'rounded-[16px] border border-border', className)}>
      <div className="flex items-center gap-2.5">
        <div className="flex size-7 shrink-0 items-center justify-center rounded-[8px] bg-raised">{icon}</div>
        <p className="flex-1 truncate text-[15px] font-medium text-ink">{label}</p>
        {action}
      </div>
      <p className={cx('text-[26px] font-medium tracking-[-0.025em] whitespace-nowrap text-ink', loading && 'animate-pulse text-ink-faint')}>{value}</p>
      {view === 'total' ? (
        <div className="flex items-end justify-between gap-3">
          <div className="flex min-w-0 shrink flex-col gap-2">
            <div className="flex items-center gap-2">
              {trend !== 'none' && change !== undefined && <ChangeBadge value={change} direction={trend} tone={good ? 'positive' : 'negative'} />}
              {note && <p className="text-[12px] whitespace-nowrap text-ink-dim">{note}</p>}
            </div>
            {compare && <p className="text-[12px] leading-4 text-ink-faint">{compare}</p>}
          </div>
          {points && points.length > 1 && <Sparkline points={points} tone={trend === 'none' ? 'neutral' : good ? 'positive' : 'negative'} />}
        </div>
      ) : (
        <div className="flex flex-col gap-3">{breakdown}</div>
      )}
    </div>
  )
}

/** The round "open" arrow used at the top right of a StatCard. */
export function OpenArrow() {
  return (
    <span className="flex size-7 shrink-0 items-center justify-center rounded-full border border-border">
      <svg width="12" height="12" viewBox="0 0 14 14" fill="none" aria-hidden>
        <path d="M4.5 9.5L9.5 4.5M5.5 4.5h4v4" stroke="#5A606B" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    </span>
  )
}
