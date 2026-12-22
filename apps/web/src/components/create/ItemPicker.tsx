import { useQueryClient } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, Combobox, Dialog, MoneyInput, SegmentedControl, TextField } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { cacheItem } from '../../lib/created'
import { errorMessage } from '../../lib/errors'
import { can } from '../../lib/grants'
import { invKeys, useInventorySettings, useItemOptions, useUnits, type Item, type ItemType, type ItemView } from '../../lib/inventory'
import { useSave } from '../../lib/mutation'
import { useBusiness } from '../../lib/queries'
import { useTaxOptions, type Tax } from '../../lib/tax'
import { Notice } from '../AuthLayout'
import { useCreateUnit } from './useCreate'

/** Where the item is used: decides the price asked for and the default kind. */
export type ItemUse = 'sale' | 'purchase' | 'stock'

const vatOnly = (x: Tax) => !x.is_withholding && !x.is_archived && (x.kind === 'PPN' || x.kind === 'PPNBM')

/** Item select for document lines. An item that isn't listed yet can be created without leaving the form. */
export function ItemPicker({
  businessId,
  use,
  stockedOnly = false,
  canCreate = true,
  value,
  onChange,
  placeholder,
  error,
  disabled,
  className,
}: {
  businessId: string
  use: ItemUse
  stockedOnly?: boolean
  canCreate?: boolean
  value: string | null | undefined
  /** item comes along so a just created one works before the lists refresh */
  onChange: (id: string | null, item?: Item) => void
  placeholder?: string
  error?: string
  disabled?: boolean
  className?: string
}) {
  const t = useT()
  const items = useItemOptions(businessId, stockedOnly)
  const grants = useBusiness(businessId).data?.grants
  const allowed = canCreate && can(grants, 'inventory', 'create')
  const [name, setName] = useState<string | null>(null)
  return (
    <>
      <Combobox
        compact
        className={className}
        value={value}
        options={items.options}
        placeholder={placeholder}
        error={error}
        disabled={disabled}
        onChange={(v) => onChange(v, v ? items.byId.get(v) : undefined)}
        create={allowed ? { label: (q) => (q ? t('create.item.named', { name: q }) : t('create.item')), onCreate: setName } : undefined}
      />
      {name !== null && (
        <QuickItemDialog
          businessId={businessId}
          use={use}
          stockedOnly={stockedOnly}
          name={name}
          onClose={() => setName(null)}
          onCreated={(it) => {
            setName(null)
            onChange(it.id, it)
          }}
        />
      )}
    </>
  )
}

function QuickItemDialog({ businessId, use, stockedOnly, name: initial, onClose, onCreated }: { businessId: string; use: ItemUse; stockedOnly: boolean; name: string; onClose: () => void; onCreated: (it: ItemView) => void }) {
  const t = useT()
  const qc = useQueryClient()
  const business = useBusiness(businessId).data
  const units = useUnits(businessId).data
  const taxes = useTaxOptions(businessId, vatOnly)
  const negativeOk = useInventorySettings(businessId).data?.allow_negative_stock ?? false
  const createUnit = useCreateUnit(businessId)
  const [name, setName] = useState(initial)
  // A stocked item starts at zero, which blocks issuing the sale it is created for.
  const [type, setType] = useState<ItemType>(use === 'sale' && !stockedOnly ? 'non_inventory' : 'inventory')
  const [price, setPrice] = useState('')
  const [pickedUnit, setUnit] = useState<string | null | undefined>(undefined)
  const [pickedTax, setTax] = useState<string | null | undefined>(undefined)
  const unitOptions = useMemo(() => (units ?? []).filter((u) => !u.is_archived).map((u) => ({ value: u.id, label: u.name, hint: u.code })), [units])
  const defaultTax = business?.is_pkp ? ([...taxes.byId.values()].find((x) => vatOnly(x) && x.code === 'PPN12')?.id ?? null) : null
  const unit = pickedUnit === undefined ? (type === 'service' ? null : (units?.find((u) => u.code === 'PCS' && !u.is_archived)?.id ?? null)) : pickedUnit
  const tax = (pickedTax === undefined ? defaultTax : pickedTax) || null
  const sale = use === 'sale'

  const save = useSave({
    mutationFn: (_: void, ctx) =>
      api.post<ItemView>(
        biz(businessId, '/items'),
        {
          name: name.trim(),
          type,
          unit_id: unit,
          track_stock: type === 'inventory',
          sell_price: sale ? price || '0' : '0',
          buy_price: sale ? '0' : price || '0',
          sales_tax_id: tax,
          purchase_tax_id: sale ? null : tax,
        },
        ctx,
      ),
    invalidate: () => [invKeys.all(businessId)],
    success: 'inventory.item.saved',
    quietCodes: ['code_taken'],
    onSuccess: (it) => {
      cacheItem(qc, businessId, it)
      onCreated(it)
    },
  })
  const fe = save.fieldErrors
  const kinds: ItemType[] = ['non_inventory', 'inventory', 'service']
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('create.item')}
      description={t('create.item.note')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('create.submit')} disabled={!name.trim()} loading={save.isPending} onClick={() => save.mutate()} />
        </>
      }
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          // React bubbles this through the portal to the document's own form.
          e.preventDefault()
          e.stopPropagation()
          if (name.trim() && !save.isPending) save.mutate()
        }}
      >
        <TextField label={t('inventory.item.name')} value={name} onChange={(e) => setName(e.target.value)} error={fe.name} autoFocus />
        {!stockedOnly && (
          <div className="flex flex-col gap-1.5">
            <p className="text-[13px] font-medium text-ink">{t('inventory.item.type')}</p>
            <SegmentedControl value={type} onChange={setType} options={kinds.map((k) => ({ value: k, label: t(`create.item.kind.${k}`) }))} />
            <p className="text-[12px] leading-4 text-ink-faint">{t(`inventory.type.${type}.help`)}</p>
          </div>
        )}
        <div className="grid grid-cols-2 gap-3">
          <MoneyInput label={t(sale ? 'inventory.item.sellPrice' : 'inventory.item.buyPrice')} value={price} onChange={setPrice} error={sale ? fe.sell_price : fe.buy_price} />
          <Combobox
            label={t('inventory.item.baseUnit')}
            value={unit}
            onChange={setUnit}
            options={unitOptions}
            placeholder={t('inventory.item.baseUnit.pick')}
            error={fe.unit_id}
            create={createUnit(setUnit)}
          />
        </div>
        <Combobox
          label={t(sale ? 'inventory.item.salesTax' : 'inventory.item.purchaseTax')}
          value={tax ?? ''}
          onChange={setTax}
          options={[{ value: '', label: t('inventory.item.tax.none') }, ...taxes.options]}
          error={fe.sales_tax_id ?? fe.purchase_tax_id}
        />
        {sale && type === 'inventory' && !negativeOk && <Notice tone="info">{t('create.item.noStock')}</Notice>}
        {save.error && Object.keys(fe).length === 0 ? <Notice tone="error">{errorMessage(save.error, t)}</Notice> : null}
        <button type="submit" className="hidden" />
      </form>
    </Dialog>
  )
}
