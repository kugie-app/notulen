import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { ItemPicker } from './create/ItemPicker'
import { useLocale, useT } from '@notulen/i18n'
import { cx, Description, ErrorText, Field, Input, Label, MoneyInput } from '@notulen/ui'
import type { Item, Unit } from '../lib/inventory'
import { formatQty, parseQty, qtyDiff } from '../lib/qty'
import { LINE, useNextLine } from '../lib/keys'

/**
 * Quantity field. value and onChange use API decimal strings ("12.5");
 * the field shows "12,5" in Indonesian. onChange gets "" when empty.
 */
export function QtyInput({
  value,
  onChange,
  label,
  helper,
  error,
  bare,
  suffix,
  className,
  disabled,
  'aria-label': ariaLabel,
}: {
  value: string
  onChange: (v: string) => void
  label?: ReactNode
  helper?: ReactNode
  error?: ReactNode
  bare?: boolean
  suffix?: ReactNode
  className?: string
  disabled?: boolean
  'aria-label'?: string
}) {
  const { locale } = useLocale()
  const show = (v: string) => (v === '' ? '' : formatQty(v, locale))
  const [text, setText] = useState(() => show(value))
  const [focused, setFocused] = useState(false)
  useEffect(() => {
    if (!focused) setText(value === '' ? '' : formatQty(value, locale))
  }, [value, focused, locale])
  const input = (
    <Input
      numeric
      inputMode="decimal"
      value={text}
      disabled={disabled}
      aria-label={ariaLabel}
      invalid={Boolean(error)}
      placeholder="0"
      end={suffix ? <span className="font-sans text-[12px] text-ink-faint">{suffix}</span> : undefined}
      boxClassName={cx(bare && 'h-8 border-transparent bg-transparent px-2 hover:border-border')}
      onFocus={() => setFocused(true)}
      onBlur={() => {
        setFocused(false)
        setText(show(value))
      }}
      onChange={(e) => {
        setText(e.target.value)
        const p = parseQty(e.target.value)
        onChange(e.target.value.trim() === '' ? '' : (p ?? value))
      }}
    />
  )
  if (bare && !label) return <div className={className}>{input}</div>
  return (
    <Field className={className} disabled={disabled}>
      {label && <Label>{label}</Label>}
      {input}
      {error ? <ErrorText>{error}</ErrorText> : helper ? <Description>{helper}</Description> : null}
    </Field>
  )
}

export type LineMode = 'adjustment' | 'transfer' | 'count'

export interface StockEditorLine {
  key: string
  item_id: string | null
  /** Unsigned quantity (counted quantity for counts) */
  qty: string
  /** Adjustments only: add (+1) or remove (−1) */
  sign: 1 | -1
  /** Adjustments only, for additions: "" or "0" = current cost */
  unit_cost: string
  description: string
}

export function newStockLine(): StockEditorLine {
  return { key: crypto.randomUUID(), item_id: null, qty: '', sign: 1, unit_cost: '', description: '' }
}

/** The lines with an item and a quantity (counts keep zero quantities: counted nothing). */
export function usedLines(lines: StockEditorLine[], mode: LineMode): StockEditorLine[] {
  return lines.filter((l) => l.item_id && l.qty !== '' && (mode === 'count' || Number(l.qty) !== 0))
}

/** Line editor for stock adjustments, transfers and counts. */
export function StockLinesEditor({
  businessId,
  mode,
  lines,
  onChange,
  itemsById,
  units,
  errors,
  disabled,
  bookQty,
}: {
  businessId: string
  mode: LineMode
  lines: StockEditorLine[]
  onChange: (lines: StockEditorLine[]) => void
  itemsById: Map<string, Item>
  units: Unit[]
  /** "lines.0.qty" style keys from the API */
  errors?: Record<string, string>
  disabled?: boolean
  /** Count mode: book quantity per item id; shows book and difference columns. */
  bookQty?: Map<string, string>
}) {
  const t = useT()
  const { locale } = useLocale()
  const showBook = mode === 'count' && bookQty !== undefined
  const unitCode = useMemo(() => new Map(units.map((u) => [u.id, u.code])), [units])
  const set = (i: number, patch: Partial<StockEditorLine>) => onChange(lines.map((l, j) => (j === i ? { ...l, ...patch } : l)))
  const head = 'font-sans text-[12px] text-ink-faint'
  const add = () => onChange([...lines, newStockLine()])
  const onKeyDown = useNextLine(lines.length, disabled ? undefined : add)
  return (
    <div className="flex flex-col" onKeyDown={onKeyDown}>
      <div className="flex h-8 items-center gap-3 border-y border-border bg-canvas px-4">
        <p className={cx(head, 'w-[260px] shrink-0')}>{t('inventory.line.item')}</p>
        {mode === 'adjustment' && <p className={cx(head, 'w-[104px] shrink-0')}>{t('inventory.line.direction')}</p>}
        {showBook && <p className={cx(head, 'w-28 shrink-0 text-right')}>{t('inventory.line.book')}</p>}
        <p className={cx(head, 'w-36 shrink-0 text-right')}>{mode === 'count' ? t('inventory.line.counted') : t('inventory.line.qty')}</p>
        {showBook && <p className={cx(head, 'w-24 shrink-0 text-right')}>{t('inventory.line.diff')}</p>}
        {mode === 'adjustment' && <p className={cx(head, 'w-40 shrink-0 text-right')}>{t('inventory.line.unitCost')}</p>}
        <p className={cx(head, 'min-w-0 flex-1')}>{t('inventory.line.description')}</p>
        <p className="w-8 shrink-0" />
      </div>
      {lines.map((l, i) => {
        const item = l.item_id ? itemsById.get(l.item_id) : undefined
        const unit = item?.unit_id ? unitCode.get(item.unit_id) : undefined
        const err = errors?.[`lines.${i}.item_id`] ?? errors?.[`lines.${i}.qty`] ?? errors?.[`lines.${i}.counted_qty`] ?? errors?.[`lines.${i}.unit_cost`]
        return (
          <div key={l.key} {...LINE} className={cx('flex flex-col border-b border-border px-4 py-1.5', err && 'bg-negative-tint/40')}>
            <div className="flex items-start gap-3">
              <div className="w-[260px] shrink-0">
                <ItemPicker businessId={businessId} use="stock" stockedOnly canCreate={mode !== 'transfer'} value={l.item_id} onChange={(v) => set(i, { item_id: v })} placeholder={t('inventory.line.pickItem')} disabled={disabled} />
              </div>
              {mode === 'adjustment' && (
                <div className="flex w-[104px] shrink-0 items-center gap-0.5 rounded-[7px] bg-raised p-0.5" role="radiogroup" aria-label={t('inventory.line.direction')}>
                  {([1, -1] as const).map((s) => (
                    <button
                      key={s}
                      type="button"
                      role="radio"
                      aria-checked={l.sign === s}
                      disabled={disabled}
                      onClick={() => set(i, { sign: s, unit_cost: s === -1 ? '' : l.unit_cost })}
                      className={cx('flex h-7 flex-1 items-center justify-center rounded-[5px] text-[12px]', l.sign === s ? 'bg-surface font-medium text-ink shadow-[var(--shadow-segment)]' : 'text-ink-dim')}
                    >
                      {s === 1 ? t('inventory.line.in') : t('inventory.line.out')}
                    </button>
                  ))}
                </div>
              )}
              {showBook && <p className="h-8 w-28 shrink-0 pt-1.5 text-right font-mono text-[13px] text-ink-dim">{l.item_id ? formatQty(bookQty.get(l.item_id) ?? '0', locale) : '–'}</p>}
              <QtyInput bare className="w-36 shrink-0" aria-label={t('inventory.line.qty')} value={l.qty} onChange={(v) => set(i, { qty: v.replace('-', '') })} suffix={unit} disabled={disabled} />
              {showBook && (() => {
                const d = l.item_id && l.qty !== '' ? qtyDiff(l.qty, bookQty.get(l.item_id) ?? '0') : null
                return <p className={cx('h-8 w-24 shrink-0 pt-1.5 text-right font-mono text-[13px]', d && d.startsWith('-') ? 'text-negative' : d && d !== '0' ? 'text-positive' : 'text-ink-faint')}>{d === null ? '–' : formatQty(d, locale)}</p>
              })()}
              {mode === 'adjustment' && (
                <MoneyInput bare className="w-40 shrink-0" aria-label={t('inventory.line.unitCost')} placeholder={l.sign === 1 ? t('inventory.line.currentCost') : '–'} value={l.unit_cost} onChange={(v) => set(i, { unit_cost: v })} disabled={disabled || l.sign === -1} />
              )}
              <input
                className="h-8 min-w-0 flex-1 rounded-[8px] border border-transparent bg-transparent px-2 font-sans text-[14px] text-ink outline-none placeholder:text-ink-faint hover:border-border focus:border-carbon"
                value={l.description}
                disabled={disabled}
                placeholder={t('inventory.line.description.placeholder')}
                aria-label={t('inventory.line.description')}
                onChange={(e) => set(i, { description: e.target.value })}
              />
              <button
                type="button"
                aria-label={t('journal.removeLine')}
                disabled={disabled || lines.length <= 1}
                onClick={() => onChange(lines.filter((_, j) => j !== i))}
                className="mt-1 flex size-7 w-8 shrink-0 items-center justify-center rounded-[6px] text-ink-faint hover:bg-raised hover:text-ink disabled:opacity-30"
              >
                <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden>
                  <path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
                </svg>
              </button>
            </div>
            {err && <p className="pt-1 pl-2 text-[12px] text-negative">{err}</p>}
          </div>
        )
      })}
      {!disabled && (
        <div className="px-4 pt-3">
          <button type="button" className="h-8 text-[13px] font-medium text-ink hover:underline" onClick={add}>
            + {t('journal.addLine')}
          </button>
        </div>
      )}
    </div>
  )
}
