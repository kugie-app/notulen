import { useMemo } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Combobox, cx, formatIDR, fromCents, Input, MoneyInput, Select, toCents, type SelectOption } from '@notulen/ui'
import { ItemPicker } from './create/ItemPicker'
import { QtyInput } from './InventoryLines'
import { useItem, useUnits, type Item } from '../lib/inventory'
import { LINE, useNextLine } from '../lib/keys'
import { newLine, roughLineAmount, type EditorLine } from '../lib/sales'
import { formatRate, useTaxes, useTaxGroups, type CalcLineResult, type Tax, type TaxGroup } from '../lib/tax'

/** Tax picker value: "" (none), "t:<tax id>", "g:<group id>" or "m:<id,id>" for several taxes. */
export function taxValue(l: Pick<EditorLine, 'tax_ids' | 'tax_group_id'>): string {
  if (l.tax_group_id) return `g:${l.tax_group_id}`
  if (l.tax_ids.length === 1) return `t:${l.tax_ids[0]}`
  if (l.tax_ids.length > 1) return `m:${l.tax_ids.join(',')}`
  return ''
}

export function fromTaxValue(v: string): Pick<EditorLine, 'tax_ids' | 'tax_group_id'> {
  if (v.startsWith('g:')) return { tax_ids: [], tax_group_id: v.slice(2) }
  if (v.startsWith('t:')) return { tax_ids: [v.slice(2)], tax_group_id: null }
  if (v.startsWith('m:')) return { tax_ids: v.slice(2).split(','), tax_group_id: null }
  return { tax_ids: [], tax_group_id: null }
}

/** Options for the line tax picker: no tax, each active tax, each tax group. */
export function useTaxPickerOptions(businessId: string): { options: SelectOption[]; taxes: Map<string, Tax>; groups: Map<string, TaxGroup> } {
  const t = useT()
  const { locale } = useLocale()
  const taxes = useTaxes(businessId)
  const groups = useTaxGroups(businessId)
  return useMemo(() => {
    const tx = taxes.data ?? []
    const gr = (groups.data ?? []).filter((g) => !g.is_archived)
    return {
      options: [
        { value: '', label: t('sales.line.noTax') },
        ...tx.filter((x) => !x.is_archived && !x.is_withholding).map((x) => ({ value: `t:${x.id}`, label: `${x.name}`, hint: formatRate(x.rate, locale) })),
        ...gr.map((g) => ({ value: `g:${g.id}`, label: g.name, hint: t('sales.line.taxGroup') })),
      ],
      taxes: new Map(tx.map((x) => [x.id, x])),
      groups: new Map(gr.map((g) => [g.id, g])),
    }
  }, [taxes.data, groups.data, t, locale])
}

/** The line fields an item fills in when picked. */
export function lineFromItem(l: EditorLine, it: Item, priced: boolean): EditorLine {
  return {
    ...l,
    item_id: it.id,
    description: it.name,
    unit_id: it.unit_id,
    unit_price: priced ? it.sell_price : l.unit_price,
    tax_ids: priced && it.sales_tax_id ? [it.sales_tax_id] : [],
    tax_group_id: null,
  }
}

function UnitPicker({ businessId, line, onChange, unitNames }: { businessId: string; line: EditorLine; onChange: (unitId: string, price?: string) => void; unitNames: Map<string, string> }) {
  const item = useItem(businessId, line.item_id ?? '', Boolean(line.item_id))
  const options = useMemo(() => {
    const it = item.data
    if (!it) return line.unit_id ? [{ value: line.unit_id, label: unitNames.get(line.unit_id) ?? '' }] : []
    const base = it.unit_id ? [{ value: it.unit_id, label: unitNames.get(it.unit_id) ?? '' }] : []
    return [...base, ...(it.units ?? []).map((u) => ({ value: u.unit_id, label: u.unit_code || u.unit_name }))]
  }, [item.data, line.unit_id, unitNames])
  if (!line.item_id || options.length <= 1) return <p className="truncate px-2 text-[13px] text-ink-faint">{line.unit_id ? unitNames.get(line.unit_id) : ''}</p>
  return (
    <Select
      value={line.unit_id}
      options={options}
      onChange={(v) => {
        const it = item.data
        const sec = it?.units?.find((u) => u.unit_id === v)
        onChange(v, v === it?.unit_id ? it?.sell_price : (sec?.sell_price ?? undefined))
      }}
    />
  )
}

/**
 * Line editor for sales documents. priced=false is a delivery: item,
 * description, quantity and unit only. results are the server's computed
 * lines (POST /tax/calculate), in the order of the non-blank lines.
 */
export function SalesLinesEditor({
  businessId,
  lines,
  onChange,
  priced = true,
  results,
  errors,
  disabled,
  remaining,
}: {
  businessId: string
  lines: EditorLine[]
  onChange: (lines: EditorLine[]) => void
  priced?: boolean
  results?: CalcLineResult[] | null
  errors?: Record<string, string>
  disabled?: boolean
  /** Per line key: what is still open on the source line, shown under the quantity */
  remaining?: Map<string, string>
}) {
  const t = useT()
  const units = useUnits(businessId)
  const unitNames = useMemo(() => new Map((units.data ?? []).map((u) => [u.id, u.code || u.name])), [units.data])
  const tax = useTaxPickerOptions(businessId)
  const set = (i: number, patch: Partial<EditorLine>) => onChange(lines.map((l, j) => (j === i ? { ...l, ...patch } : l)))
  const add = () => onChange([...lines, newLine()])
  const onKeyDown = useNextLine(lines.length, disabled ? undefined : add)
  // Map each editor row to its position among the lines sent to the server.
  let used = -1
  const apiIndex = lines.map((l) => (l.item_id || l.description.trim() ? ++used : -1))
  const err = (i: number, f: string) => (apiIndex[i]! >= 0 ? errors?.[`lines.${apiIndex[i]}.${f}`] : undefined)
  const taxOptions = (l: EditorLine) => {
    const v = taxValue(l)
    if (!v.startsWith('m:')) return tax.options
    return [...tax.options, { value: v, label: l.tax_ids.map((id) => tax.taxes.get(id)?.name ?? '?').join(' + ') }]
  }
  // Priced lines fit on one row from 960px. Narrower, the item gets its own row
  // and the figures go below it, so the tax and the total stay in view.
  const head = priced
    ? 'hidden grid-cols-[minmax(200px,1fr)_84px_84px_128px_72px_150px_124px_28px] @min-[960px]:grid'
    : 'grid min-w-fit grid-cols-[minmax(240px,1fr)_110px_110px_28px]'
  const row = priced
    ? 'relative grid-cols-[1fr_1fr_1.6fr_1fr] @min-[660px]:grid-cols-[84px_84px_minmax(110px,1fr)_72px_minmax(120px,1fr)_minmax(104px,auto)] @min-[960px]:static @min-[960px]:grid-cols-[minmax(200px,1fr)_84px_84px_128px_72px_150px_124px_28px]'
    : 'min-w-fit grid-cols-[minmax(240px,1fr)_110px_110px_28px]'
  const label = (text: string, right = false) => priced && <p className={cx('px-2 text-[11px] text-ink-faint @min-[960px]:hidden', right && 'text-right')}>{text}</p>

  return (
    <div onKeyDown={onKeyDown} className="@container overflow-x-auto rounded-[10px] border border-border bg-surface">
      <div className={cx('items-center gap-2 border-b border-border bg-canvas px-4 py-2 text-[12px] text-ink-faint', head)}>
        <p>{t('sales.line.item')}</p>
        <p className="text-right">{t('sales.line.qty')}</p>
        <p>{t('sales.line.unit')}</p>
        {priced && (
          <>
            <p className="text-right">{t('sales.line.price')}</p>
            <p className="text-right">{t('sales.line.discount')}</p>
            <p>{t('sales.line.tax')}</p>
            <p className="text-right">{t('sales.line.total')}</p>
          </>
        )}
        <span />
      </div>
      {lines.map((l, i) => {
        const r = apiIndex[i]! >= 0 ? results?.[apiIndex[i]!] : undefined
        const linked = Boolean(l.quote_line_id || l.order_line_id || l.delivery_line_id)
        return (
          <div key={l.key} {...LINE} className={cx('grid items-start gap-2 border-b border-border px-4 py-2 [&>*]:min-w-0', row)}>
            <div className={cx('flex min-w-0 flex-col gap-1', priced && 'col-span-full pr-8 @min-[960px]:col-span-1 @min-[960px]:pr-0')}>
              <ItemPicker
                businessId={businessId}
                use="sale"
                value={l.item_id}
                disabled={disabled || (linked && Boolean(l.delivery_line_id))}
                placeholder={t('sales.line.itemPlaceholder')}
                error={err(i, 'item_id')}
                onChange={(_, it) => set(i, it ? lineFromItem(l, it, priced) : { item_id: null })}
              />
              <Input
                boxClassName="h-7 border-transparent bg-transparent px-2 hover:border-border"
                className="text-[12px] text-ink-dim"
                value={l.description}
                disabled={disabled}
                invalid={Boolean(err(i, 'description'))}
                placeholder={t('sales.line.description')}
                onChange={(e) => set(i, { description: e.target.value })}
              />
            </div>
            <div className="flex flex-col items-end gap-0.5">
              {label(t('sales.line.qty'), true)}
              <QtyInput bare className="w-full" value={l.qty} disabled={disabled} aria-label={t('sales.line.qty')} error={err(i, 'qty')} onChange={(v) => set(i, { qty: v })} />
              {remaining?.has(l.key) && <p className="pr-2 text-[11px] text-ink-faint">{t('sales.line.remaining', { qty: remaining.get(l.key) ?? '' })}</p>}
              {err(i, 'qty') && <p className="pr-2 text-[11px] text-negative">{err(i, 'qty')}</p>}
            </div>
            <div className={cx('min-w-0', priced ? '@min-[960px]:pt-0.5' : 'pt-0.5')}>
              {label(t('sales.line.unit'))}
              <UnitPicker businessId={businessId} line={l} unitNames={unitNames} onChange={(unitId, price) => set(i, { unit_id: unitId, ...(priced && price ? { unit_price: price } : {}) })} />
              {err(i, 'unit_id') && <p className="px-2 text-[11px] text-negative">{err(i, 'unit_id')}</p>}
            </div>
            {priced && (
              <>
                <div className="flex flex-col gap-0.5">
                  {label(t('sales.line.price'), true)}
                  <MoneyInput bare value={l.unit_price} disabled={disabled} aria-label={t('sales.line.price')} onChange={(v) => set(i, { unit_price: v })} />
                </div>
                <div className="flex flex-col gap-0.5">
                  {label(t('sales.line.discount'), true)}
                  <QtyInput
                    bare
                    className="w-full"
                    value={l.discount.percent === '0' ? '' : l.discount.percent}
                    disabled={disabled}
                    suffix="%"
                    aria-label={t('sales.line.discount')}
                    error={err(i, 'discount')}
                    onChange={(v) => set(i, { discount: { percent: v || '0', amount: '0' } })}
                  />
                </div>
                <div className="col-span-2 flex min-w-0 flex-col gap-0.5 @min-[660px]:col-span-1">
                  {label(t('sales.line.tax'))}
                  <Combobox compact value={taxValue(l)} options={taxOptions(l)} disabled={disabled} error={err(i, 'tax_ids')} onChange={(v) => set(i, fromTaxValue(v ?? ''))} />
                </div>
                <div className="col-span-2 flex flex-col gap-0.5 @min-[660px]:col-span-1">
                  {label(t('sales.line.total'), true)}
                  <p className="pt-2 pr-1 text-right font-mono text-[13px] font-medium whitespace-nowrap text-ink">
                    {r ? formatIDR(lineAmount(r), { symbol: false }) : <span className="text-ink-faint">{formatIDR(roughLineAmount(l.qty, l.unit_price, l.discount), { symbol: false })}</span>}
                  </p>
                </div>
              </>
            )}
            <button
              type="button"
              disabled={disabled}
              aria-label={t('sales.line.remove')}
              className={cx('mt-1.5 flex size-6 items-center justify-center rounded-[6px] text-ink-faint hover:bg-raised hover:text-negative disabled:opacity-40', priced && 'absolute top-2 right-4 @min-[960px]:static')}
              onClick={() => onChange(lines.length === 1 ? [newLine()] : lines.filter((_, j) => j !== i))}
            >
              <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden>
                <path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
            </button>
          </div>
        )
      })}
      {!disabled && (
        <button type="button" className="flex h-11 w-full items-center gap-2 px-5 text-left text-[14px] text-ink hover:bg-canvas" onClick={add}>
          + {t('sales.line.add')}
        </button>
      )}
      {errors?.lines && <p className="px-5 pb-3 text-[12px] text-negative">{errors.lines}</p>}
    </div>
  )
}

/** The line amount shown in the editor: qty × price after the line discount, before the document discount (as entered, so inclusive when prices include tax). */
function lineAmount(r: CalcLineResult): string {
  return fromCents((toCents(r.gross) ?? 0n) - (toCents(r.line_discount) ?? 0n))
}
