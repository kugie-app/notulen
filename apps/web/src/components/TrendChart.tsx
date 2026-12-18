import { useState } from 'react'
import { formatDate, type Locale } from '@notulen/i18n'
import { formatIDR, formatIDRShort } from '@notulen/ui'
import { chartScale, linePath } from '../lib/chart'

export interface TrendPoint {
  /** YYYY-MM */
  month: string
  a: string
  b: string
}

const W = 680
const H = 192
const BASE = 170
const TOP = 12
const X0 = 6
const X1 = 674

/**
 * Two lines over months (Paper D1): a in ink, b in grey, a baseline and the
 * first and last month labels. Hovering a month shows both values.
 */
export function TrendChart({ points, labelA, labelB, locale }: { points: TrendPoint[]; labelA: string; labelB: string; locale: Locale }) {
  const [hover, setHover] = useState<number | null>(null)
  const a = points.map((p) => Number(p.a))
  const b = points.map((p) => Number(p.b))
  const scale = chartScale([...a, ...b], { x0: X0, x1: X1, top: TOP, base: BASE, n: points.length })
  const step = points.length > 1 ? (X1 - X0) / (points.length - 1) : 0
  const month = (m: string) => formatDate(`${m}-01`, locale, 'monthYear')
  const h = hover !== null ? points[hover] : undefined
  return (
    <div className="relative">
      <svg viewBox={`0 0 ${W} ${H}`} width="100%" role="img" aria-label={`${labelA} / ${labelB}`} onMouseLeave={() => setHover(null)} className="block">
        <line x1={X0} y1={BASE} x2={X1} y2={BASE} stroke="#E5E7EB" />
        {hover !== null && <line x1={scale.x(hover)} y1={TOP} x2={scale.x(hover)} y2={BASE} stroke="#E5E7EB" strokeDasharray="3 3" />}
        <path d={linePath(b, scale)} fill="none" stroke="#B9BDC5" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
        <path d={linePath(a, scale)} fill="none" stroke="#1C1B18" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
        {hover !== null && (
          <>
            <circle cx={scale.x(hover)} cy={scale.y(b[hover] ?? 0)} r="3" fill="#B9BDC5" />
            <circle cx={scale.x(hover)} cy={scale.y(a[hover] ?? 0)} r="3" fill="#1C1B18" />
          </>
        )}
        {points.map((p, i) => (
          <rect key={p.month} x={scale.x(i) - step / 2} y={0} width={Math.max(step, 1)} height={BASE} fill="transparent" onMouseEnter={() => setHover(i)}>
            <title>{`${month(p.month)}: ${labelA} ${formatIDR(p.a)} · ${labelB} ${formatIDR(p.b)}`}</title>
          </rect>
        ))}
        {points.length > 0 && (
          <>
            <text x={X0} y={188} fontFamily="Geist, sans-serif" fontSize="11" fill="#8B909A">
              {formatDate(`${points[0]!.month}-01`, locale, 'monthYear')}
            </text>
            <text x={X1} y={188} textAnchor="end" fontFamily="Geist, sans-serif" fontSize="11" fill="#8B909A">
              {formatDate(`${points[points.length - 1]!.month}-01`, locale, 'monthYear')}
            </text>
          </>
        )}
      </svg>
      {h && (
        <div className="pointer-events-none absolute top-0 right-0 flex flex-col items-end gap-0.5 rounded-[8px] border border-border bg-surface px-3 py-2 text-[12px] shadow-[var(--shadow-pop)]">
          <span className="text-ink-dim">{month(h.month)}</span>
          <span className="font-mono text-ink">
            {labelA} {formatIDRShort(h.a, locale)}
          </span>
          <span className="font-mono text-ink-faint">
            {labelB} {formatIDRShort(h.b, locale)}
          </span>
        </div>
      )}
    </div>
  )
}
