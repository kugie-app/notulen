// Tiny helpers for the dashboard's inline SVG chart (no chart library).

export interface Scale {
  x: (i: number) => number
  y: (v: number) => number
}

/** Maps index → x across [x0, x1] and value → y with max at top and min (or 0) at base. */
export function chartScale(values: number[], o: { x0: number; x1: number; top: number; base: number; n: number }): Scale {
  const finite = values.filter((v) => Number.isFinite(v))
  const max = Math.max(0, ...finite)
  const min = Math.min(0, ...finite)
  const range = max - min || 1
  const step = o.n > 1 ? (o.x1 - o.x0) / (o.n - 1) : 0
  return {
    x: (i) => round(o.x0 + i * step),
    y: (v) => round(o.base - ((Number.isFinite(v) ? v : 0) - min) / range * (o.base - o.top)),
  }
}

const round = (n: number) => Math.round(n * 10) / 10

/** "M x y L x y ..." through every value; "" for no values. */
export function linePath(values: number[], s: Scale): string {
  return values.map((v, i) => `${i === 0 ? 'M' : 'L'}${s.x(i)} ${s.y(v)}`).join(' ')
}
