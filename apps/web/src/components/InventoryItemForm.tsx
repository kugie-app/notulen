import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, Card, Checkbox, Combobox, Dialog, MoneyInput, Select, TextField, Textarea } from '@notulen/ui'
import { api, biz, isApiError } from '../lib/api'
import { errorMessage } from '../lib/errors'
import { can } from '../lib/grants'
import { invKeys, ITEM_TYPES, useItemCategories, useUnits, type ItemInput, type ItemView } from '../lib/inventory'
import { useAccountOptions } from '../lib/ledger'
import { useSave } from '../lib/mutation'
import { useBusiness } from '../lib/queries'
import { useTaxOptions } from '../lib/tax'
import { useUnsaved } from '../lib/unsaved'
import type { AccountRow } from '../lib/types'
import { FieldRow } from './Settings'
import { Notice } from './AuthLayout'
import { CoretaxCodePicker } from './InventoryCoretaxPicker'
import { QtyInput } from './InventoryLines'
import { useCreateCategory, useCreateUnit } from './create/useCreate'

interface UnitRow {
  key: string
  unit_id: string | null
  factor: string
  sell_price: string
}

type Form = Omit<ItemInput, 'units'> & { units: UnitRow[] }

const blank: Form = {
  code: '',
  name: '',
  description: '',
  type: 'inventory',
  category_id: null,
  unit_id: null,
  units: [],
  sku: '',
  barcode: '',
  sell_price: '',
  buy_price: '',
  sales_tax_id: null,
  purchase_tax_id: null,
  coretax_code: '',
  coretax_kind: 'goods',
  income_account_id: null,
  expense_account_id: null,
  inventory_account_id: null,
  cogs_account_id: null,
  costing_method: 'average',
  track_stock: true,
  min_stock: '',
  is_archived: false,
}

function fromItem(it: ItemView): Form {
  return {
    code: it.code,
    name: it.name,
    description: it.description,
    type: it.type,
    category_id: it.category_id,
    unit_id: it.unit_id,
    units: (it.units ?? []).map((u) => ({ key: crypto.randomUUID(), unit_id: u.unit_id, factor: u.factor, sell_price: u.sell_price ?? '' })),
    sku: it.sku,
    barcode: it.barcode,
    sell_price: it.sell_price,
    buy_price: it.buy_price,
    sales_tax_id: it.sales_tax_id,
    purchase_tax_id: it.purchase_tax_id,
    coretax_code: it.coretax_code,
    coretax_kind: it.coretax_kind,
    income_account_id: it.income_account_id,
    expense_account_id: it.expense_account_id,
    inventory_account_id: it.inventory_account_id,
    cogs_account_id: it.cogs_account_id,
    costing_method: it.costing_method,
    track_stock: it.track_stock,
    min_stock: Number(it.min_stock) === 0 ? '' : it.min_stock,
    is_archived: it.is_archived,
  }
}

function toInput(f: Form): ItemInput {
  return {
    ...f,
    sell_price: f.sell_price || '0',
    buy_price: f.buy_price || '0',
    min_stock: f.min_stock || '0',
    track_stock: f.type === 'inventory' && f.track_stock,
    units: f.units.filter((u) => u.unit_id).map((u) => ({ unit_id: u.unit_id!, factor: u.factor || '0', sell_price: u.sell_price || null })),
  }
}

const isInventoryAccount = (a: AccountRow) => a.category === 'inventory'

/** Create or edit an item. Type, base unit, stock tracking and costing lock once stock has moved (409 item_has_stock). */
export function InventoryItemForm({ businessId, item, copyFrom }: { businessId: string; item: ItemView | null; /** Start a new item as a copy of this one */ copyFrom?: ItemView }) {
  const t = useT()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const [f, setF] = useState<Form>(() => (item ? fromItem(item) : copyFrom ? { ...fromItem(copyFrom), code: '', sku: '', barcode: '', is_archived: false } : blank))
  const unsaved = useUnsaved(f)
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((x) => ({ ...x, [k]: v }))
  const units = useUnits(businessId).data ?? []
  const unitOptions = units.filter((u) => !u.is_archived || u.id === f.unit_id || f.units.some((r) => r.unit_id === u.id)).map((u) => ({ value: u.id, label: u.name, hint: u.code }))
  const categories = (useItemCategories(businessId).data ?? []).filter((c) => !c.is_archived || c.id === f.category_id).map((c) => ({ value: c.id, label: c.name }))
  const taxes = useTaxOptions(businessId)
  const { options: accounts } = useAccountOptions(businessId)
  const { options: inventoryAccounts } = useAccountOptions(businessId, isInventoryAccount)
  const editable = item ? can(grants, 'inventory', 'edit') : can(grants, 'inventory', 'create')
  const createUnit = useCreateUnit(businessId)
  const createCategory = useCreateCategory(businessId)
  const [confirmDelete, setConfirmDelete] = useState(false)

  const save = useSave({
    mutationFn: ({ form: v }: { form: Form; another?: boolean }, ctx) => (item ? api.put<ItemView>(biz(businessId, `/items/${item.id}`), toInput(v)) : api.post<ItemView>(biz(businessId, '/items'), toInput(v), ctx)),
    optimistic: item ? { queryKey: () => invKeys.item(businessId, item.id), update: (old, { form: v }) => (old ? { ...(old as ItemView), ...toInput(v), units: (old as ItemView).units } : old) } : undefined,
    invalidate: () => [invKeys.all(businessId)],
    success: (r, v) => (v.another ? t('form.savedNumber', { number: r.name }) : t('inventory.item.saved')),
    quietCodes: ['item_has_stock', 'code_taken'],
    onSuccess: (r, v) => {
      unsaved.markSaved()
      // The next item usually shares its type, category, unit and taxes with this one.
      if (v.another) setF((x) => ({ ...x, code: '', name: '', description: '', units: [], sku: '', barcode: '', sell_price: '', buy_price: '', coretax_code: '', min_stock: '' }))
      else if (!item) void navigate({ to: '/b/$businessId/inventory/items/$itemId', params: { businessId, itemId: r.id } })
    },
  })
  const remove = useSave({
    mutationFn: () => api.delete(biz(businessId, `/items/${item!.id}`)),
    invalidate: () => [invKeys.all(businessId)],
    success: 'inventory.item.deleted',
    onSuccess: () => {
      setConfirmDelete(false)
      void navigate({ to: '/b/$businessId/inventory', params: { businessId } })
    },
  })
  const errs = save.fieldErrors
  const conflict = isApiError(save.error) && (save.error.code === 'item_has_stock' || save.error.code === 'code_taken') ? (save.error.code === 'code_taken' ? t('inventory.codeTaken') : errorMessage(save.error, t)) : null
  const stocked = f.type === 'inventory'

  const setUnit = (i: number, patch: Partial<UnitRow>) => set('units', f.units.map((u, j) => (j === i ? { ...u, ...patch } : u)))
  const baseCode = units.find((u) => u.id === f.unit_id)?.code ?? ''

  return (
    <form
      className="flex flex-col gap-6"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate({ form: f })
      }}
    >
      {unsaved.dialog}
      <fieldset disabled={!editable} className="flex flex-col gap-6">
        <Card title={t('inventory.item.section.basic')} padded>
          <FieldRow>
            <TextField label={t('inventory.item.name')} value={f.name} onChange={(e) => set('name', e.target.value)} error={errs.name} autoFocus={!item} required />
            <TextField label={t('inventory.item.code')} value={f.code} onChange={(e) => set('code', e.target.value)} placeholder={t('inventory.item.code.auto')} error={errs.code} />
          </FieldRow>
          <FieldRow>
            <Select
              label={t('inventory.item.type')}
              value={f.type}
              onChange={(v) => setF((x) => ({ ...x, type: v, track_stock: v === 'inventory', coretax_kind: v === 'service' ? 'service' : x.coretax_kind }))}
              options={ITEM_TYPES.map((ty) => ({ value: ty, label: t(`inventory.type.${ty}`) }))}
              helper={t(`inventory.type.${f.type}.help`)}
              error={errs.type}
            />
            <Combobox label={t('inventory.item.category')} value={f.category_id} onChange={(v) => set('category_id', v)} options={categories} placeholder={t('inventory.item.category.none')} create={createCategory((id) => set('category_id', id))} error={errs.category_id} />
          </FieldRow>
          <Textarea label={t('inventory.item.description')} rows={2} value={f.description} onChange={(e) => set('description', e.target.value)} />
          <FieldRow>
            <TextField label={t('inventory.item.sku')} value={f.sku} onChange={(e) => set('sku', e.target.value)} />
            <TextField label={t('inventory.item.barcode')} numeric value={f.barcode} onChange={(e) => set('barcode', e.target.value)} />
          </FieldRow>
        </Card>

        <Card title={t('inventory.item.section.units')} padded>
          <Combobox label={t('inventory.item.baseUnit')} value={f.unit_id} onChange={(v) => set('unit_id', v)} options={unitOptions} placeholder={t('inventory.item.baseUnit.pick')} create={createUnit((id) => set('unit_id', id))} helper={t('inventory.item.baseUnit.help')} error={errs.unit_id} />
          {f.units.map((u, i) => (
            <div key={u.key} className="flex items-end gap-3">
              <Combobox className="flex-1" label={i === 0 ? t('inventory.item.altUnit') : undefined} value={u.unit_id} onChange={(v) => setUnit(i, { unit_id: v })} options={unitOptions.filter((o) => o.value !== f.unit_id)} error={errs[`units.${i}.unit_id`]} />
              <QtyInput className="w-40" label={i === 0 ? t('inventory.item.factor') : undefined} value={u.factor} onChange={(v) => setUnit(i, { factor: v })} suffix={baseCode} error={errs[`units.${i}.factor`]} />
              <MoneyInput className="w-48" label={i === 0 ? t('inventory.item.altPrice') : undefined} value={u.sell_price} onChange={(v) => setUnit(i, { sell_price: v })} placeholder={t('inventory.item.altPrice.none')} />
              <Button variant="ghost" size="sm" className="mb-1" label={t('common.delete')} onClick={() => set('units', f.units.filter((_, j) => j !== i))} />
            </div>
          ))}
          <div>
            <button type="button" className="text-[13px] font-medium text-ink hover:underline" onClick={() => set('units', [...f.units, { key: crypto.randomUUID(), unit_id: null, factor: '', sell_price: '' }])}>
              + {t('inventory.item.addUnit')}
            </button>
          </div>
        </Card>

        <Card title={t('inventory.item.section.prices')} padded>
          <FieldRow>
            <MoneyInput label={t('inventory.item.sellPrice')} value={f.sell_price} onChange={(v) => set('sell_price', v)} error={errs.sell_price} />
            <MoneyInput label={t('inventory.item.buyPrice')} value={f.buy_price} onChange={(v) => set('buy_price', v)} error={errs.buy_price} />
          </FieldRow>
          <FieldRow>
            <Combobox label={t('inventory.item.salesTax')} value={f.sales_tax_id} onChange={(v) => set('sales_tax_id', v)} options={taxes.options} placeholder={t('inventory.item.tax.none')} error={errs.sales_tax_id} />
            <Combobox label={t('inventory.item.purchaseTax')} value={f.purchase_tax_id} onChange={(v) => set('purchase_tax_id', v)} options={taxes.options} placeholder={t('inventory.item.tax.none')} error={errs.purchase_tax_id} />
          </FieldRow>
          <FieldRow>
            <CoretaxCodePicker
              businessId={businessId}
              kind={f.coretax_kind}
              value={f.coretax_code}
              onChange={(v) => set('coretax_code', v)}
              label={t('inventory.item.coretaxCode')}
              helper={t('inventory.item.coretaxCode.help')}
              error={errs.coretax_code}
            />
            <Select
              label={t('inventory.item.coretaxKind')}
              value={f.coretax_kind}
              onChange={(v) => setF((x) => ({ ...x, coretax_kind: v, coretax_code: v === x.coretax_kind ? x.coretax_code : '' }))}
              options={[
                { value: 'goods', label: t('inventory.coretax.goods') },
                { value: 'service', label: t('inventory.coretax.service') },
              ]}
              error={errs.coretax_kind}
            />
          </FieldRow>
        </Card>

        {stocked && (
          <Card title={t('inventory.item.section.stock')} padded>
            <Checkbox checked={f.track_stock} onChange={(v) => set('track_stock', v)} label={t('inventory.item.trackStock')} description={t('inventory.item.trackStock.help')} />
            <FieldRow>
              <Select
                label={t('inventory.item.costing')}
                value={f.costing_method}
                onChange={(v) => set('costing_method', v)}
                options={[
                  { value: 'average', label: t('inventory.costing.average') },
                  { value: 'fifo', label: t('inventory.costing.fifo') },
                ]}
                helper={t('inventory.item.costing.help')}
                error={errs.costing_method}
              />
              <QtyInput label={t('inventory.item.minStock')} value={f.min_stock} onChange={(v) => set('min_stock', v)} suffix={baseCode} helper={t('inventory.item.minStock.help')} error={errs.min_stock} />
            </FieldRow>
          </Card>
        )}

        <Card title={t('inventory.item.section.accounts')} meta={t('inventory.item.accounts.meta')} padded>
          <FieldRow>
            <Combobox label={t('inventory.item.incomeAccount')} value={f.income_account_id} onChange={(v) => set('income_account_id', v)} options={accounts} placeholder={t('inventory.item.account.default')} error={errs.income_account_id} />
            <Combobox label={t('inventory.item.expenseAccount')} value={f.expense_account_id} onChange={(v) => set('expense_account_id', v)} options={accounts} placeholder={t('inventory.item.account.default')} error={errs.expense_account_id} />
          </FieldRow>
          {stocked && (
            <FieldRow>
              <Combobox label={t('inventory.item.inventoryAccount')} value={f.inventory_account_id} onChange={(v) => set('inventory_account_id', v)} options={inventoryAccounts} placeholder={t('inventory.item.account.default')} error={errs.inventory_account_id} />
              <Combobox label={t('inventory.item.cogsAccount')} value={f.cogs_account_id} onChange={(v) => set('cogs_account_id', v)} options={accounts} placeholder={t('inventory.item.account.default')} error={errs.cogs_account_id} />
            </FieldRow>
          )}
        </Card>

        {item && <Checkbox checked={f.is_archived} onChange={(v) => set('is_archived', v)} label={t('inventory.item.archive')} description={t('inventory.item.archive.help')} />}
      </fieldset>

      {conflict && <Notice tone="error">{conflict}</Notice>}
      <div className="flex items-center justify-end gap-2">
        {item && can(grants, 'inventory', 'delete') && <Button variant="ghost" className="mr-auto !text-negative" label={t('common.delete')} onClick={() => setConfirmDelete(true)} />}
        {editable && !item && !copyFrom && <Button variant="secondary" label={t('form.saveAnother')} disabled={save.isPending} onClick={() => save.mutate({ form: f, another: true })} />}
        {editable && <Button type="submit" label={t('common.save')} loading={save.isPending} />}
      </div>

      {item && (
        <Dialog
          open={confirmDelete}
          onClose={() => setConfirmDelete(false)}
          size="sm"
          title={t('inventory.item.delete.title')}
          description={t('inventory.item.delete.body')}
          footer={
            <>
              <Button variant="ghost" label={t('common.cancel')} onClick={() => setConfirmDelete(false)} />
              <Button variant="danger" label={t('common.delete')} loading={remove.isPending} onClick={() => remove.mutate()} />
            </>
          }
        />
      )}
    </form>
  )
}
