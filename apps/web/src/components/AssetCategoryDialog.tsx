import { useEffect, useMemo, useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Button, Checkbox, Combobox, Dialog, Select, TextField } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { assetKeys, useFiscalGroups, type AssetCategory, type DepMethod } from '../lib/assets'
import { useAccountOptions } from '../lib/ledger'
import { useSave } from '../lib/mutation'
import type { AccountRow } from '../lib/types'

interface Form {
  name: string
  asset_account_id: string | null
  accumulated_account_id: string | null
  expense_account_id: string | null
  method: DepMethod
  useful_life_months: string
  fiscal_group: string
  fiscal_method: DepMethod
  is_archived: boolean
}

const blank: Form = {
  name: '',
  asset_account_id: null,
  accumulated_account_id: null,
  expense_account_id: null,
  method: 'straight_line',
  useful_life_months: '48',
  fiscal_group: 'kelompok_1',
  fiscal_method: 'straight_line',
  is_archived: false,
}

const isFixedAsset = (a: AccountRow) => a.category === 'fixed_asset'
const isAccumulated = (a: AccountRow) => a.category === 'depreciation' || a.category === 'fixed_asset'
const isExpense = (a: AccountRow) => a.category === 'expense' || a.category === 'other_expense' || a.category === 'cogs'

/** The API body: accounts left empty fall back to the account mappings. */
function body(f: Form) {
  return { ...f, name: f.name.trim(), useful_life_months: f.method === 'none' ? 0 : Number(f.useful_life_months) || 0 }
}

/** Create or edit an asset category. */
export function AssetCategoryDialog({
  businessId,
  open,
  onClose,
  category,
  canDelete,
}: {
  businessId: string
  open: boolean
  onClose: () => void
  /** The category to edit; null to create */
  category: AssetCategory | null
  canDelete: boolean
}) {
  const t = useT()
  const { locale } = useLocale()
  const [f, setF] = useState<Form>(blank)
  useEffect(() => {
    if (!open) return
    setF(
      category
        ? {
            name: category.name,
            asset_account_id: category.asset_account_id,
            accumulated_account_id: category.accumulated_account_id,
            expense_account_id: category.expense_account_id,
            method: category.method,
            useful_life_months: String(category.useful_life_months),
            fiscal_group: category.fiscal_group,
            fiscal_method: category.fiscal_method,
            is_archived: category.is_archived,
          }
        : blank,
    )
  }, [open, category])
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((x) => ({ ...x, [k]: v }))

  const groups = useFiscalGroups(businessId)
  const assetAccounts = useAccountOptions(businessId, isFixedAsset)
  const accumAccounts = useAccountOptions(businessId, isAccumulated)
  const expenseAccounts = useAccountOptions(businessId, isExpense)
  const group = groups.data?.find((g) => g.key === f.fiscal_group)
  const straightOnly = group ? group.building || !group.depreciable : false
  const groupOptions = useMemo(
    () => (groups.data ?? []).map((g) => ({ value: g.key, label: locale === 'en' ? g.label_en : g.label, hint: g.depreciable ? t('assets.years', { n: g.years }) : undefined })),
    [groups.data, locale, t],
  )

  const key = assetKeys.categories(businessId)
  const create = useSave({
    mutationFn: (v: Form, ctx) => api.post<AssetCategory>(biz(businessId, '/asset-categories'), body(v), ctx),
    invalidate: () => [key],
    success: 'assets.cat.saved',
    quietCodes: ['name_taken'],
    onSuccess: onClose,
  })
  const update = useSave({
    mutationFn: (v: Form) => api.patch<AssetCategory>(biz(businessId, `/asset-categories/${category!.id}`), body(v)),
    optimistic: {
      queryKey: () => key,
      update: (old, v) => ((old as AssetCategory[] | undefined) ?? []).map((c) => (c.id === category?.id ? { ...c, ...body(v) } : c)),
    },
    invalidate: () => [key],
    success: 'assets.cat.saved',
    quietCodes: ['name_taken'],
    onSuccess: onClose,
  })
  const remove = useSave({
    mutationFn: () => api.delete(biz(businessId, `/asset-categories/${category!.id}`)),
    optimistic: { queryKey: () => key, update: (old) => ((old as AssetCategory[] | undefined) ?? []).filter((c) => c.id !== category?.id) },
    invalidate: () => [key],
    success: 'assets.cat.deleted',
    onSuccess: onClose,
  })
  const save = category ? update : create
  const errs = save.fieldErrors
  const nameTaken = (save.error as { code?: string } | null)?.code === 'name_taken'

  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={category ? t('assets.cat.edit') : t('assets.cat.new')}
      footer={
        <>
          {category && canDelete && category.usage_count === 0 && (
            <Button variant="ghost" className="mr-auto !text-negative" label={t('common.delete')} loading={remove.isPending} onClick={() => remove.mutate()} />
          )}
          {category && canDelete && category.usage_count > 0 && (
            <p className="mr-auto max-w-[280px] text-[12px] leading-4 text-ink-faint">{t('assets.cat.inUse', { count: category.usage_count })}</p>
          )}
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} onClick={() => save.mutate(f)} />
        </>
      }
    >
      <TextField label={t('assets.cat.name')} value={f.name} onChange={(e) => set('name', e.target.value)} error={errs.name ?? (nameTaken ? t('error.name_taken') : undefined)} autoFocus />
      <div className="flex gap-3 [&>*]:flex-1">
        <Select
          label={t('assets.f.method')}
          value={f.method}
          onChange={(v) => set('method', v)}
          options={(['straight_line', 'declining_balance', 'none'] as const).map((m) => ({ value: m, label: t(`assets.method.${m}`) }))}
          error={errs.method}
        />
        <TextField
          label={t('assets.f.life')}
          numeric
          inputMode="numeric"
          disabled={f.method === 'none'}
          value={f.method === 'none' ? '' : f.useful_life_months}
          onChange={(e) => set('useful_life_months', e.target.value.replace(/\D/g, ''))}
          error={errs.useful_life_months}
        />
      </div>
      <div className="flex gap-3 [&>*]:flex-1">
        <Select
          label={t('assets.f.fiscalGroup')}
          value={f.fiscal_group}
          onChange={(v) => {
            const g = groups.data?.find((x) => x.key === v)
            setF((x) => ({ ...x, fiscal_group: v, fiscal_method: g && (g.building || !g.depreciable) ? 'straight_line' : x.fiscal_method }))
          }}
          options={groupOptions}
          error={errs.fiscal_group}
        />
        <Select
          label={t('assets.f.fiscalMethod')}
          value={f.fiscal_method}
          onChange={(v) => set('fiscal_method', v)}
          options={(['straight_line', 'declining_balance'] as const).map((m) => ({ value: m, label: t(`assets.method.${m}`), disabled: m === 'declining_balance' && straightOnly }))}
          helper={straightOnly ? t('assets.f.fiscalMethod.help') : undefined}
          error={errs.fiscal_method}
        />
      </div>
      <Combobox label={t('assets.f.assetAccount')} value={f.asset_account_id} onChange={(v) => set('asset_account_id', v)} options={assetAccounts.options} placeholder={t('assets.f.accountDefault')} error={errs.asset_account_id} />
      <Combobox
        label={t('assets.f.accumAccount')}
        value={f.accumulated_account_id}
        onChange={(v) => set('accumulated_account_id', v)}
        options={accumAccounts.options}
        placeholder={t('assets.f.accountDefault')}
        error={errs.accumulated_account_id}
      />
      <Combobox
        label={t('assets.f.expenseAccount')}
        value={f.expense_account_id}
        onChange={(v) => set('expense_account_id', v)}
        options={expenseAccounts.options}
        placeholder={t('assets.f.accountDefault')}
        error={errs.expense_account_id}
      />
      {category && <Checkbox checked={f.is_archived} onChange={(v) => set('is_archived', v)} label={t('assets.cat.archive')} />}
    </Dialog>
  )
}
