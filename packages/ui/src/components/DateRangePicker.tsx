import { Popover, PopoverButton, PopoverPanel } from '@headlessui/react'
import { useMemo, useState } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { cx } from '../lib/cx'
import { Button } from './Button'

export interface DateRange {
  /** YYYY-MM-DD */
  from: string
  /** YYYY-MM-DD */
  to: string
}

export interface DateRangePreset {
  key: string
  label: string
  range: DateRange
}

const pad = (n: number) => String(n).padStart(2, '0')
export const isoDate = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
const parse = (s: string) => {
  const [y, m, d] = s.split('-').map(Number)
  return new Date(y ?? 1970, (m ?? 1) - 1, d ?? 1)
}

/** Common presets, computed from today: today, last 7 days, month to date, last month, this quarter, this year. */
export function defaultPresets(t: (k: 'ui.range.today' | 'ui.range.last7' | 'ui.range.monthToDate' | 'ui.range.lastMonth' | 'ui.range.quarter' | 'ui.range.year') => string, today = new Date()): DateRangePreset[] {
  const y = today.getFullYear()
  const m = today.getMonth()
  const q = Math.floor(m / 3) * 3
  const iso = isoDate
  return [
    { key: 'today', label: t('ui.range.today'), range: { from: iso(today), to: iso(today) } },
    { key: 'last7', label: t('ui.range.last7'), range: { from: iso(new Date(y, m, today.getDate() - 6)), to: iso(today) } },
    { key: 'mtd', label: t('ui.range.monthToDate'), range: { from: iso(new Date(y, m, 1)), to: iso(today) } },
    { key: 'lastMonth', label: t('ui.range.lastMonth'), range: { from: iso(new Date(y, m - 1, 1)), to: iso(new Date(y, m, 0)) } },
    { key: 'quarter', label: t('ui.range.quarter'), range: { from: iso(new Date(y, q, 1)), to: iso(new Date(y, q + 3, 0)) } },
    { key: 'year', label: t('ui.range.year'), range: { from: iso(new Date(y, 0, 1)), to: iso(new Date(y, 11, 31)) } },
  ]
}

/** Paper DateRangePicker in a popover: presets on the left, one month calendar on the right. */
export function DateRangePicker({ value, onChange, presets, className }: { value: DateRange; onChange: (r: DateRange) => void; presets?: DateRangePreset[]; className?: string }) {
  const t = useT()
  const { locale } = useLocale()
  const allPresets = useMemo(() => presets ?? defaultPresets(t), [presets, t])
  const active = allPresets.find((p) => p.range.from === value.from && p.range.to === value.to)
  return (
    <Popover className={cx('relative', className)}>
      <PopoverButton className="flex h-8 items-center gap-2 rounded-[7px] border border-border-strong bg-surface px-2.5 font-sans text-[13px] text-ink outline-none data-[open]:border-carbon">
        <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden>
          <path d="M3 4.5h10v8.5H3zM3 7h10M5.5 2.5v3M10.5 2.5v3" stroke="#6D6C6B" strokeWidth="1.3" strokeLinecap="round" />
        </svg>
        {active ? active.label : `${formatDate(value.from, locale)} – ${formatDate(value.to, locale)}`}
      </PopoverButton>
      <PopoverPanel anchor="bottom start" className="z-50 [--anchor-gap:6px]">
        {({ close }) => <RangePanel value={value} presets={allPresets} onApply={(r) => { onChange(r); close() }} onCancel={() => close()} />}
      </PopoverPanel>
    </Popover>
  )
}

function RangePanel({ value, presets, onApply, onCancel }: { value: DateRange; presets: DateRangePreset[]; onApply: (r: DateRange) => void; onCancel: () => void }) {
  const t = useT()
  const { locale } = useLocale()
  const [draft, setDraft] = useState<{ from: string; to: string | null }>({ from: value.from, to: value.to })
  const [month, setMonth] = useState(() => {
    const d = parse(value.to)
    return new Date(d.getFullYear(), d.getMonth(), 1)
  })
  const todayIso = isoDate(new Date())
  const heads = [1, 2, 3, 4, 5, 6, 7].map((i) => new Intl.DateTimeFormat(locale === 'id' ? 'id-ID' : 'en-GB', { weekday: 'short' }).format(new Date(2024, 0, i)))
  const first = (month.getDay() + 6) % 7
  const days = new Date(month.getFullYear(), month.getMonth() + 1, 0).getDate()
  const cells: Array<string | null> = []
  for (let i = 0; i < first; i++) cells.push(null)
  for (let d = 1; d <= days; d++) cells.push(isoDate(new Date(month.getFullYear(), month.getMonth(), d)))
  while (cells.length % 7 !== 0) cells.push(null)
  const weeks: Array<Array<string | null>> = []
  for (let i = 0; i < cells.length; i += 7) weeks.push(cells.slice(i, i + 7))
  const to = draft.to ?? draft.from
  const pick = (d: string) => {
    if (draft.to === null) setDraft(d < draft.from ? { from: d, to: draft.from } : { from: draft.from, to: d })
    else setDraft({ from: d, to: null })
  }
  const activePreset = presets.find((p) => p.range.from === draft.from && p.range.to === to)?.key
  const fieldCls = 'flex h-8 flex-1 items-center rounded-[7px] border px-2.5 text-[13px] whitespace-nowrap text-ink'
  return (
    <div className="flex rounded-[12px] border border-border bg-surface font-sans shadow-[var(--shadow-pop)]">
      <div className="flex w-[196px] flex-col gap-0.5 border-r border-border p-2">
        {presets.map((p) => (
          <button
            key={p.key}
            type="button"
            onClick={() => {
              setDraft(p.range)
              const d = parse(p.range.to)
              setMonth(new Date(d.getFullYear(), d.getMonth(), 1))
            }}
            className={cx('rounded-[6px] px-2.5 py-[7px] text-left text-[13px] whitespace-nowrap', p.key === activePreset ? 'bg-raised font-medium text-ink' : 'text-ink-dim hover:bg-raised/60')}
          >
            {p.label}
          </button>
        ))}
      </div>
      <div className="flex flex-col gap-3.5 p-4">
        <div className="flex items-center gap-2">
          <div className={cx(fieldCls, draft.to === null ? 'border-border-strong' : 'border-carbon shadow-[0_0_0_3px_var(--color-focus)]')}>{formatDate(draft.from, locale)}</div>
          <p className="text-[13px] text-ink-faint">–</p>
          <div className={cx(fieldCls, draft.to === null ? 'border-carbon shadow-[0_0_0_3px_var(--color-focus)]' : 'border-border-strong')}>{formatDate(to, locale)}</div>
        </div>
        <div className="flex items-center justify-between">
          <button type="button" aria-label={t('ui.range.prev')} onClick={() => setMonth(new Date(month.getFullYear(), month.getMonth() - 1, 1))}>
            <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden>
              <path d="M10 4L6 8l4 4" stroke="#5A606B" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          </button>
          <p className="text-[13px] font-semibold text-ink capitalize">{formatDate(month, locale, 'monthYear')}</p>
          <button type="button" aria-label={t('ui.range.next')} onClick={() => setMonth(new Date(month.getFullYear(), month.getMonth() + 1, 1))}>
            <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden>
              <path d="M6 4l4 4-4 4" stroke="#5A606B" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          </button>
        </div>
        <div className="flex flex-col gap-0.5">
          <div className="flex">
            {heads.map((h) => (
              <p key={h} className="w-9 pb-1 text-center text-[11px] text-ink-faint">
                {h}
              </p>
            ))}
          </div>
          {weeks.map((wk, wi) => (
            <div key={wi} className="flex">
              {wk.map((d, di) => {
                if (!d) return <div key={di} className="h-8 w-9" />
                const inRange = d >= draft.from && d <= to
                const edge = d === draft.from || d === to
                return (
                  <div key={di} className={cx('flex h-8 w-9 items-center justify-center', inRange && !edge && 'bg-carbon-tint', edge && 'rounded-[7px]')}>
                    <button
                      type="button"
                      onClick={() => pick(d)}
                      className={cx(
                        'flex h-[30px] w-8 items-center justify-center rounded-[7px] border text-[13px]',
                        edge ? 'border-transparent bg-ink font-medium text-white' : d === todayIso ? 'border-border-strong text-ink' : 'border-transparent text-ink hover:bg-raised',
                      )}
                    >
                      {Number(d.slice(8))}
                    </button>
                  </div>
                )
              })}
            </div>
          ))}
        </div>
        <div className="flex justify-end gap-2 border-t border-border pt-3">
          <Button variant="ghost" size="sm" label={t('common.cancel')} onClick={onCancel} />
          <Button variant="inverse" size="sm" label={t('ui.range.apply')} onClick={() => onApply({ from: draft.from, to })} />
        </div>
      </div>
    </div>
  )
}
