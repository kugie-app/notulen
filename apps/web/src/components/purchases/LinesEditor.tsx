import { useMemo } from 'react'
import { useT } from '@notulen/i18n'
import { Amount, Combobox, cx, Input, MoneyInput, Select, type SelectOption } from '@notulen/ui'
import { useAssetCategories } from '../../lib/assets'
import { useItemOptions, useUnits, type Item } from '../../lib/inventory'
import { ItemPicker } from '../create/ItemPicker'
import { useAccountOptions } from '../../lib/ledger'
import type { BillLine, BillLineType, OrderLine } from '../../lib/purchases'
import { noDiscount } from '../../lib/purchases'
import type { CalcLine, CalcLineResult, Tax } from '../../lib/tax'
import { useTaxOptions } from '../../lib/tax'
import { QtyInput } from '../InventoryLines'
import { LINE, useNextLine } from '../../lib/keys'

/** One line being edited on a purchase order or bill. */
export interface DraftLine {
  key: string
  id?: string
  line_type: BillLineType
  item_id: string | null
  account_id: string | null
  asset_category_id: string | null
  asset_name: string
  description: string
  qty: string
  unit_id: string | null
  unit_price: string
  /** Line discount in percent, "" for none */
  discount_percent: string
  discount_amount: string
  /** PPN or PPnBM tax id, "" for none */
  vat: string
  /** PPh tax id, "" for none */
  pph: string
  /** Other taxes the line already had (kept as they are) */
  extra_tax_ids: string[]
  tax_group_id: string | null
  order_line_id: string | null
  receipt_line_id: string | null
}

export function newDraftLine(type: BillLineType = 'item'): DraftLine {
  return {
    key: crypto.randomUUID(),
    line_type: type,
    item_id: null,
    account_id: null,
    asset_category_id: null,
    asset_name: '',
    description: '',
    qty: '1',
    unit_id: null,
    unit_price: '',
    discount_percent: '',
    discount_amount: '0',
    vat: '',
    pph: '',
    extra_tax_ids: [],
    tax_group_id: null,
    order_line_id: null,
    receipt_line_id: null,
  }
}

function splitTaxes(ids: string[] | null | undefined, taxes: Map<string, Tax>): Pick<DraftLine, 'vat' | 'pph' | 'extra_tax_ids'> {
  let vat = ''
  let pph = ''
  const extra: string[] = []
  for (const id of ids ?? []) {
    const tx = taxes.get(id)
    if (tx?.is_withholding && !pph) pph = id
    else if (tx && tx.kind === 'PPN' && !vat) vat = id
    else extra.push(id)
  }
  return { vat, pph, extra_tax_ids: extra }
}

const pctOf = (d: { percent: string } | null | undefined) => (d && Number(d.percent) !== 0 ? d.percent : '')

/** A saved bill line → editor line. */
export function draftFromBillLine(l: BillLine, taxes: Map<string, Tax>): DraftLine {
  return {
    ...newDraftLine(l.line_type),
    id: l.id,
    item_id: l.item_id,
    account_id: l.account_id,
    asset_category_id: l.asset_category_id,
    asset_name: l.asset_name,
    description: l.description,
    qty: l.qty,
    unit_id: l.unit_id,
    unit_price: l.unit_price,
    discount_percent: pctOf(l.discount),
    discount_amount: l.discount?.amount ?? '0',
    ...splitTaxes(l.tax_ids, taxes),
    tax_group_id: l.tax_group_id ?? null,
    order_line_id: l.order_line_id,
    receipt_line_id: l.receipt_line_id,
  }
}

/** A saved order line → editor line. */
export function draftFromOrderLine(l: OrderLine, taxes: Map<string, Tax>): DraftLine {
  return {
    ...newDraftLine(l.item_id ? 'item' : 'account'),
    id: l.id,
    item_id: l.item_id,
    account_id: l.account_id,
    description: l.description,
    qty: l.qty,
    unit_id: l.unit_id,
    unit_price: l.unit_price,
    discount_percent: pctOf(l.discount),
    discount_amount: l.discount?.amount ?? '0',
    ...splitTaxes(l.tax_ids, taxes),
    tax_group_id: l.tax_group_id ?? null,
  }
}

export function lineTaxIds(l: DraftLine): string[] {
  return [l.vat, l.pph, ...l.extra_tax_ids].filter(Boolean)
}

/** Lines worth sending: something picked or described, with a quantity. */
export function usedDraftLines(lines: DraftLine[]): DraftLine[] {
  return lines.filter((l) => (l.item_id || l.account_id || l.asset_category_id || l.description.trim()) && l.qty !== '')
}

function lineDiscount(l: DraftLine) {
  return { percent: l.discount_percent || '0', amount: l.discount_amount || '0' }
}

export function toCalcLine(l: DraftLine): CalcLine {
  return { qty: l.qty || '0', unit_price: l.unit_price || '0', discount: lineDiscount(l), tax_ids: l.tax_group_id ? [] : lineTaxIds(l), tax_group_id: l.tax_group_id }
}

export function toBillLineInput(l: DraftLine) {
  return {
    id: l.id,
    line_type: l.line_type,
    item_id: l.line_type === 'item' ? l.item_id : null,
    account_id: l.line_type === 'asset' ? null : l.account_id,
    asset_category_id: l.line_type === 'asset' ? l.asset_category_id : null,
    asset_name: l.line_type === 'asset' ? l.asset_name : '',
    order_line_id: l.order_line_id,
    receipt_line_id: l.receipt_line_id,
    description: l.description,
    qty: l.qty,
    unit_id: l.unit_id,
    unit_price: l.unit_price || '0',
    discount: lineDiscount(l),
    tax_ids: l.tax_group_id ? null : lineTaxIds(l),
    tax_group_id: l.tax_group_id,
  }
}

export function toOrderLineInput(l: DraftLine) {
  return {
    id: l.id,
    item_id: l.line_type === 'item' ? l.item_id : null,
    account_id: l.line_type === 'item' ? null : l.account_id,
    description: l.description,
    qty: l.qty,
    unit_id: l.unit_id,
    unit_price: l.unit_price || '0',
    discount: lineDiscount(l),
    tax_ids: l.tax_group_id ? null : lineTaxIds(l),
    tax_group_id: l.tax_group_id,
  }
}

export { noDiscount }

const head = 'font-sans text-[12px] text-ink-faint'

/**
 * Paper's lines box (aV5): item or expense account, quantity, unit price and
 * the total the tax engine returned. Each line has a second row for the
 * description, discount and taxes (PPN and PPh).
 */
export function LinesEditor({
  businessId,
  mode,
  lines,
  onChange,
  results,
  errors,
  disabled,
}: {
  businessId: string
  mode: 'order' | 'bill'
  lines: DraftLine[]
  onChange: (lines: DraftLine[]) => void
  /** Per-line results from POST /tax/calculate, same order as usedDraftLines(lines) */
  results?: CalcLineResult[]
  errors?: Record<string, string>
  disabled?: boolean
}) {
  const t = useT()
  const items = useItemOptions(businessId)
  const units = useUnits(businessId)
  const accFilter = useMemo(() => (a: { category: string }) => !['cash_bank', 'receivable', 'payable'].includes(a.category), [])
  const accounts = useAccountOptions(businessId, accFilter)
  const cats = useAssetCategories(businessId)
  const vatFilter = useMemo(() => (x: Tax) => !x.is_withholding && (x.kind === 'PPN' || x.kind === 'PPNBM'), [])
  const pphFilter = useMemo(() => (x: Tax) => x.is_withholding, [])
  const vat = useTaxOptions(businessId, vatFilter)
  const pph = useTaxOptions(businessId, pphFilter)
  const unitCode = useMemo(() => new Map((units.data ?? []).map((u) => [u.id, u.code])), [units.data])
  const catOptions: SelectOption[] = useMemo(() => (cats.data ?? []).filter((c) => !c.is_archived).map((c) => ({ value: c.id, label: c.name })), [cats.data])
  const add = () => onChange([...lines, newDraftLine(lines.at(-1)?.line_type ?? 'item')])
  const onKeyDown = useNextLine(lines.length, disabled ? undefined : add)
  const none: SelectOption = { value: '', label: t('purchases.line.noTax') }

  const used = usedDraftLines(lines)
  const resultFor = (l: DraftLine) => {
    const i = used.indexOf(l)
    return i >= 0 ? results?.[i] : undefined
  }
  const set = (i: number, patch: Partial<DraftLine>) => onChange(lines.map((l, j) => (j === i ? { ...l, ...patch } : l)))
  const pickItem = (i: number, id: string | null, it?: Item) => {
    const l = lines[i]
    if (!l) return
    set(i, {
      item_id: id,
      description: it && (!l.description || l.description === (l.item_id ? items.byId.get(l.item_id)?.name : '')) ? it.name : l.description,
      unit_price: it && !l.unit_price ? it.buy_price : l.unit_price,
      unit_id: it ? it.unit_id : null,
      vat: it?.purchase_tax_id && !l.vat && vat.byId.get(it.purchase_tax_id)?.kind === 'PPN' ? it.purchase_tax_id : l.vat,
      account_id: it?.expense_account_id ?? l.account_id,
    })
  }
  // Column titles, repeated on each line while the header row is hidden.
  const label = (text: string) => <p className="px-2 text-right text-[11px] text-ink-faint @min-[760px]:hidden">{text}</p>
  const types: BillLineType[] = mode === 'bill' ? ['item', 'account', 'asset'] : ['item', 'account']

  return (
    <div onKeyDown={onKeyDown} className="@container flex flex-col rounded-[10px] border border-border bg-surface">
      <div className="hidden h-[34px] items-center gap-3 rounded-t-[10px] border-b border-border bg-canvas px-4 @min-[760px]:flex">
        <div className="w-3 shrink-0" />
        <p className={cx(head, 'min-w-0 flex-1')}>{t('purchases.line.what')}</p>
        <p className={cx(head, 'w-[96px] shrink-0 text-right')}>{t('purchases.line.qty')}</p>
        <p className={cx(head, 'w-[130px] shrink-0 text-right')}>{t('purchases.line.price')}</p>
        <p className={cx(head, 'w-[140px] shrink-0 text-right')}>{t('purchases.line.total')}</p>
        <div className="w-7 shrink-0" />
      </div>
      {lines.map((l, i) => {
        const r = resultFor(l)
        const n = used.indexOf(l)
        const err =
          errors?.[`lines.${n}.item_id`] ??
          errors?.[`lines.${n}.account_id`] ??
          errors?.[`lines.${n}.asset_category_id`] ??
          errors?.[`lines.${n}.asset_name`] ??
          errors?.[`lines.${n}.qty`] ??
          errors?.[`lines.${n}.unit_id`] ??
          errors?.[`lines.${n}.unit_price`] ??
          errors?.[`lines.${n}.tax_ids`] ??
          errors?.[`lines.${n}.receipt_line_id`] ??
          errors?.[`lines.${n}.order_line_id`]
        const unit = l.unit_id ? unitCode.get(l.unit_id) : l.item_id ? unitCode.get(items.byId.get(l.item_id)?.unit_id ?? '') : undefined
        const fromSource = Boolean(l.receipt_line_id || l.order_line_id)
        return (
          <div key={l.key} {...LINE} className={cx('flex flex-col gap-1 border-b border-border px-4 py-2', err && 'bg-negative-tint/40')}>
            <div className="flex flex-wrap items-start gap-x-3 gap-y-1 @min-[760px]:flex-nowrap">
              <div className="mt-3 flex w-3 shrink-0 flex-col gap-0.5 opacity-50" aria-hidden>
                <div className="h-[1.5px] bg-ink-faint" />
                <div className="h-[1.5px] bg-ink-faint" />
                <div className="h-[1.5px] bg-ink-faint" />
              </div>
              <div className="flex min-w-0 basis-[calc(100%-24px)] items-start gap-2 @min-[760px]:flex-1 @min-[760px]:basis-0">
                <div className="flex w-[124px] shrink-0 items-center gap-0.5 rounded-[7px] bg-raised p-0.5" role="radiogroup" aria-label={t('purchases.line.type')}>
                  {types.map((ty) => (
                    <button
                      key={ty}
                      type="button"
                      role="radio"
                      aria-checked={l.line_type === ty}
                      disabled={disabled || fromSource}
                      onClick={() => set(i, { line_type: ty })}
                      className={cx('flex h-7 flex-1 items-center justify-center rounded-[5px] text-[12px]', l.line_type === ty ? 'bg-surface font-medium text-ink shadow-[var(--shadow-segment)]' : 'text-ink-dim')}
                    >
                      {t(`purchases.line.type.${ty}`)}
                    </button>
                  ))}
                </div>
                {l.line_type === 'item' && (
                  <ItemPicker businessId={businessId} use="purchase" className="min-w-0 flex-1" value={l.item_id} onChange={(v, it) => pickItem(i, v, it)} placeholder={t('purchases.line.pickItem')} disabled={disabled || fromSource} />
                )}
                {l.line_type === 'account' && (
                  <Combobox compact className="min-w-0 flex-1" value={l.account_id} onChange={(v) => set(i, { account_id: v })} options={accounts.options} placeholder={t('purchases.line.pickAccount')} disabled={disabled} />
                )}
                {l.line_type === 'asset' && (
                  <div className="flex min-w-0 flex-1 gap-2">
                    <Combobox compact className="w-[48%] shrink-0" value={l.asset_category_id} onChange={(v) => set(i, { asset_category_id: v })} options={catOptions} placeholder={t('purchases.line.pickAssetCategory')} disabled={disabled} />
                    <Input
                      aria-label={t('purchases.line.assetName')}
                      placeholder={t('purchases.line.assetName')}
                      value={l.asset_name}
                      disabled={disabled}
                      boxClassName="h-8 border-transparent bg-transparent px-2 hover:border-border"
                      onChange={(e) => set(i, { asset_name: e.target.value })}
                    />
                  </div>
                )}
              </div>
              <div className="ml-6 w-[96px] shrink-0 @min-[760px]:ml-0">
                {label(t('purchases.line.qty'))}
                <QtyInput bare className="w-full" aria-label={t('purchases.line.qty')} value={l.qty} onChange={(v) => set(i, { qty: v.replace('-', '') })} suffix={unit} disabled={disabled} />
              </div>
              <div className="w-[130px] shrink-0">
                {label(t('purchases.line.price'))}
                <MoneyInput bare aria-label={t('purchases.line.price')} value={l.unit_price} onChange={(v) => set(i, { unit_price: v })} disabled={disabled} />
              </div>
              <div className="ml-auto min-w-0 @min-[760px]:ml-0 @min-[760px]:w-[140px] @min-[760px]:shrink-0">
                {label(t('purchases.line.total'))}
                <p className="flex h-8 items-center justify-end font-mono text-[13px] font-medium text-ink">{r ? <Amount value={r.total} symbol={false} /> : '–'}</p>
              </div>
              <button
                type="button"
                aria-label={t('purchases.line.remove')}
                disabled={disabled || lines.length <= 1}
                onClick={() => onChange(lines.filter((_, j) => j !== i))}
                className="mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-[6px] text-ink-faint hover:bg-raised hover:text-ink disabled:opacity-30"
              >
                <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden>
                  <path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
                </svg>
              </button>
            </div>
            <div className="flex flex-wrap items-center gap-2 pl-6">
              <input
                className="h-8 min-w-[180px] flex-1 rounded-[8px] border border-transparent bg-transparent px-2 font-sans text-[13px] text-ink-dim outline-none placeholder:text-ink-faint hover:border-border focus:border-carbon"
                value={l.description}
                disabled={disabled}
                placeholder={t('purchases.line.description')}
                aria-label={t('purchases.line.description')}
                onChange={(e) => set(i, { description: e.target.value })}
              />
              <label className="flex items-center gap-1 text-[12px] text-ink-faint">
                {t('purchases.line.discount')}
                <input
                  inputMode="decimal"
                  className="h-8 w-14 rounded-[8px] border border-transparent bg-transparent px-2 text-right font-mono text-[13px] text-ink outline-none hover:border-border focus:border-carbon"
                  value={l.discount_percent}
                  disabled={disabled}
                  placeholder="0"
                  aria-label={t('purchases.line.discountPercent')}
                  onChange={(e) => set(i, { discount_percent: e.target.value.replace(',', '.').replace(/[^\d.]/g, '') })}
                />
                %
              </label>
              {l.tax_group_id ? (
                <button type="button" className="h-8 rounded-[6px] px-2 text-[12px] text-ink-dim hover:bg-raised" disabled={disabled} onClick={() => set(i, { tax_group_id: null })}>
                  {t('purchases.line.taxGroup')} ×
                </button>
              ) : (
                <>
                  <Select className="w-[150px]" value={l.vat} onChange={(v) => set(i, { vat: v })} options={[none, ...vat.options]} placeholder={t('purchases.line.vat')} disabled={disabled} />
                  <Select className="w-[170px]" value={l.pph} onChange={(v) => set(i, { pph: v })} options={[{ value: '', label: t('purchases.line.noPph') }, ...pph.options]} placeholder={t('purchases.line.pph')} disabled={disabled} />
                </>
              )}
            </div>
            {err && <p className="pl-6 text-[12px] text-negative">{err}</p>}
          </div>
        )
      })}
      {!disabled && (
        <div className="flex gap-4 px-4 py-2">
          <button type="button" className="h-8 text-[13px] font-medium text-ink hover:underline" onClick={add}>
            + {t('purchases.line.add')}
          </button>
        </div>
      )}
    </div>
  )
}
