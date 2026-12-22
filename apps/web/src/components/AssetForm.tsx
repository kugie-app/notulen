import { useMemo, useState, type ReactNode } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useLocale, useT } from '@notulen/i18n'
import { buttonClasses, Card, Checkbox, Combobox, DateInput, MoneyInput, SegmentedControl, Select, TextField, Textarea } from '@notulen/ui'
import { api, biz, isApiError } from '../lib/api'
import {
  applyCategory,
  assetKeys,
  diffInput,
  formToInput,
  useAssetCategories,
  useFiscalGroups,
  type AcquisitionUiMode,
  type Asset,
  type AssetDetail,
  type AssetForm as Form,
  type AssetInput,
  type DepMethod,
} from '../lib/assets'
import { useAccountOptions } from '../lib/ledger'
import { useSave } from '../lib/mutation'
import { useUnsaved } from '../lib/unsaved'
import { useMappings } from '../lib/queries'
import type { AccountRow } from '../lib/types'
import { ContactPicker } from './create/ContactPicker'
import { SaveButton } from './SaveButton'

// Stable filters for the account pickers (useAccountOptions memoises on them).
const isFixedAsset = (a: AccountRow) => a.category === 'fixed_asset'
const isAccumulated = (a: AccountRow) => a.category === 'depreciation' || a.category === 'fixed_asset'
const isExpense = (a: AccountRow) => a.category === 'expense' || a.category === 'other_expense' || a.category === 'cogs'

const METHODS: DepMethod[] = ['straight_line', 'declining_balance', 'none']

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card title={title} padded>
      {children}
    </Card>
  )
}

function Row({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap gap-3 [&>*]:min-w-[200px] [&>*]:flex-1">{children}</div>
}

/** New-asset and edit-asset form. On edit, only changed fields are sent. */
export function AssetForm({ businessId, initial, asset }: { businessId: string; initial: Form; asset?: AssetDetail }) {
  const t = useT()
  const { locale } = useLocale()
  const navigate = useNavigate()
  const [f, setF] = useState<Form>(initial)
  const unsaved = useUnsaved(f)
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((x) => ({ ...x, [k]: v }))

  const categories = useAssetCategories(businessId)
  const groups = useFiscalGroups(businessId)
  const mappings = useMappings(businessId)
  const assetAccounts = useAccountOptions(businessId, isFixedAsset)
  const accumAccounts = useAccountOptions(businessId, isAccumulated)
  const expenseAccounts = useAccountOptions(businessId, isExpense)
  const allAccounts = useAccountOptions(businessId)
  const openingEquity = mappings.data?.mappings.find((m) => m.key === 'opening_balance_equity')?.account_id ?? ''

  const group = groups.data?.find((g) => g.key === f.fiscal_group)
  const straightOnly = group ? group.building || !group.depreciable : false

  const categoryOptions = useMemo(
    () => (categories.data ?? []).filter((c) => !c.is_archived || c.id === f.category_id).map((c) => ({ value: c.id, label: c.name })),
    [categories.data, f.category_id],
  )
  const groupOptions = useMemo(
    () =>
      (groups.data ?? []).map((g) => ({
        value: g.key,
        label: locale === 'en' ? g.label_en : g.label,
        hint: !g.depreciable
          ? t('assets.f.fiscalGroup.hintLand')
          : g.building
            ? t('assets.f.fiscalGroup.hintBuilding', { years: g.years, sl: g.straight_line_rate })
            : t('assets.f.fiscalGroup.hint', { years: g.years, sl: g.straight_line_rate, db: g.declining_balance_rate }),
      })),
    [groups.data, locale, t],
  )

  // Posted depreciation (or a disposal) locks the figures, dates, methods and accounts.
  const fin = Boolean(asset && (asset.has_posted_depreciation || asset.status === 'disposed'))
  const pickCategory = (id: string | null) => {
    const c = categories.data?.find((x) => x.id === id)
    // With locked figures a new category only changes the label, not the defaults.
    setF((x) => (c ? (fin ? { ...x, category_id: c.id } : applyCategory(x, c)) : { ...x, category_id: '' }))
  }
  const pickGroup = (key: string) => {
    const g = groups.data?.find((x) => x.key === key)
    setF((x) => ({ ...x, fiscal_group: key, fiscal_method: g && (g.building || !g.depreciable) ? 'straight_line' : x.fiscal_method }))
  }
  const pickMode = (mode: AcquisitionUiMode) =>
    setF((x) => ({
      ...x,
      mode,
      credit_account_id: mode === 'opening' && (!x.credit_account_id || x.mode !== 'opening') ? openingEquity : mode === 'credit' && x.mode === 'opening' ? '' : x.credit_account_id,
    }))

  const done = (a: Asset) => {
    unsaved.markSaved()
    void navigate({ to: '/b/$businessId/assets/$assetId', params: { businessId, assetId: a.id } })
  }
  const lockedCodes = ['depreciation_posted', 'asset_disposed']
  const create = useSave({
    mutationFn: (v: AssetInput, ctx) => api.post<Asset>(biz(businessId, '/assets'), v, ctx),
    invalidate: () => [assetKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'assets.created',
    onSuccess: done,
  })
  const update = useSave({
    mutationFn: (v: AssetInput) => api.patch<Asset>(biz(businessId, `/assets/${asset!.id}`), v),
    invalidate: () => [assetKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'assets.saved',
    quietCodes: lockedCodes,
    onSuccess: done,
  })
  const save = asset ? update : create
  const errs = save.fieldErrors
  const lockedCode = isApiError(update.error) && lockedCodes.includes(update.error.code) ? update.error.code : null

  const submit = () => {
    const input = formToInput(f)
    if (!asset) return create.mutate(input)
    const changes = diffInput(formToInput(initial), input)
    if (Object.keys(changes).length === 0) return done(asset)
    update.mutate(changes)
  }

  const depreciates = f.method !== 'none'
  return (
    <div className="flex flex-col gap-5">
      {unsaved.dialog}
      {(lockedCode || fin) && (
        <div role="alert" className="rounded-[8px] bg-warning-tint px-4 py-3 text-[13px] leading-[19px] text-warning">
          {t(lockedCode === 'depreciation_posted' || (!lockedCode && asset?.status !== 'disposed') ? 'assets.locked.posted' : 'assets.locked.disposed')}{' '}
          {asset && (
            <Link to="/b/$businessId/assets/$assetId" params={{ businessId, assetId: asset.id }} className="font-medium underline">
              {asset.number}
            </Link>
          )}
        </div>
      )}

      <Section title={t('assets.section.basic')}>
        <Row>
          <TextField label={t('assets.f.name')} value={f.name} onChange={(e) => set('name', e.target.value)} error={errs.name} autoFocus={!asset} />
          <Combobox
            label={t('assets.f.category')}
            value={f.category_id || null}
            onChange={pickCategory}
            options={categoryOptions}
            placeholder={t('assets.f.category.none')}
            helper={t('assets.f.category.help')}
            error={errs.category_id}
          />
        </Row>
        <Row>
          <DateInput label={t('assets.f.acquisitionDate')} disabled={fin} value={f.acquisition_date} onChange={(v) => set('acquisition_date', v)} error={errs.acquisition_date} />
          <DateInput
            label={t('assets.f.depreciationStart')} disabled={fin}
            value={f.depreciation_start}
            onChange={(v) => set('depreciation_start', v)}
            min={f.acquisition_date || undefined}
            helper={t('assets.f.depreciationStart.help')}
            error={errs.depreciation_start}
          />
        </Row>
        <Row>
          <MoneyInput label={t('assets.f.cost')} disabled={fin} value={f.cost} onChange={(v) => set('cost', v)} error={errs.cost} />
          <MoneyInput label={t('assets.f.residual')} disabled={fin} value={f.residual_value} onChange={(v) => set('residual_value', v)} error={errs.residual_value} />
          <TextField label={t('assets.f.quantity')} numeric inputMode="decimal" value={f.quantity} onChange={(e) => set('quantity', e.target.value)} error={errs.quantity} />
        </Row>
        <Row>
          <TextField label={t('assets.f.location')} value={f.location} onChange={(e) => set('location', e.target.value)} error={errs.location} />
          <ContactPicker businessId={businessId} kind="supplier"
            label={t('assets.f.supplier')}
            value={f.contact_id || null}
            onChange={(v) => set('contact_id', v ?? '')}
            placeholder={t('assets.f.supplier.none')}
            error={errs.contact_id}
          />
        </Row>
        <Textarea label={t('assets.f.description')} rows={2} value={f.description} onChange={(e) => set('description', e.target.value)} />
      </Section>

      <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
        <Section title={t('assets.section.depreciation')}>
          <Select label={t('assets.f.method')} disabled={fin} value={f.method} onChange={(v) => set('method', v)} options={METHODS.map((m) => ({ value: m, label: t(`assets.method.${m}`) }))} error={errs.method} />
          {depreciates && (
            <TextField
              label={t('assets.f.life')} disabled={fin}
              numeric
              inputMode="numeric"
              value={f.useful_life_months}
              onChange={(e) => set('useful_life_months', e.target.value.replace(/\D/g, ''))}
              helper={Number(f.useful_life_months) >= 12 ? t('assets.years', { n: Math.round((Number(f.useful_life_months) / 12) * 10) / 10 }) : undefined}
              error={errs.useful_life_months}
            />
          )}
          {f.method === 'declining_balance' && <Checkbox checked={f.switch_to_straight_line} onChange={(v) => set('switch_to_straight_line', v)} label={t('assets.f.switch')} disabled={fin} />}
        </Section>
        <Section title={t('assets.section.fiscal')}>
          <Select label={t('assets.f.fiscalGroup')} value={f.fiscal_group} onChange={pickGroup} options={groupOptions} error={errs.fiscal_group} disabled={groups.isPending || fin} />
          <Select
            label={t('assets.f.fiscalMethod')} disabled={fin}
            value={f.fiscal_method}
            onChange={(v) => set('fiscal_method', v)}
            options={(['straight_line', 'declining_balance'] as const).map((m) => ({ value: m, label: t(`assets.method.${m}`), disabled: m === 'declining_balance' && straightOnly }))}
            helper={straightOnly ? t('assets.f.fiscalMethod.help') : undefined}
            error={errs.fiscal_method}
          />
        </Section>
      </div>

      <Section title={t('assets.section.accounts')}>
        <p className="text-[13px] text-ink-faint">{t('assets.f.accounts.help')}</p>
        <Row>
          <Combobox
            label={t('assets.f.assetAccount')} disabled={fin}
            value={f.asset_account_id || null}
            onChange={(v) => set('asset_account_id', v ?? '')}
            options={assetAccounts.options}
            placeholder={t('assets.f.accountDefault')}
            error={errs.asset_account_id}
          />
          <Combobox
            label={t('assets.f.accumAccount')} disabled={fin}
            value={f.accumulated_account_id || null}
            onChange={(v) => set('accumulated_account_id', v ?? '')}
            options={accumAccounts.options}
            placeholder={t('assets.f.accountDefault')}
            error={errs.accumulated_account_id}
          />
          <Combobox
            label={t('assets.f.expenseAccount')} disabled={fin}
            value={f.expense_account_id || null}
            onChange={(v) => set('expense_account_id', v ?? '')}
            options={expenseAccounts.options}
            placeholder={t('assets.f.accountDefault')}
            error={errs.expense_account_id}
          />
        </Row>
      </Section>

      <Section title={t('assets.section.acquisition')}>
        <fieldset disabled={fin} className={fin ? 'pointer-events-none opacity-60' : undefined}>
          <SegmentedControl<AcquisitionUiMode>
            value={f.mode}
            onChange={pickMode}
            options={(['paid', 'credit', 'opening'] as const).map((m) => ({ value: m, label: t(`assets.mode.${m}`) }))}
          />
        </fieldset>
        <p className="text-[13px] leading-[19px] text-ink-dim">{t(`assets.mode.${f.mode}.help`)}</p>
        {errs.acquisition_mode && <p className="text-[13px] text-negative">{errs.acquisition_mode}</p>}
        {f.mode !== 'paid' && (
          <Row>
            <Combobox
              label={t(f.mode === 'opening' ? 'assets.f.openingAccount' : 'assets.f.creditAccount')}
              disabled={fin}
              value={f.credit_account_id || null}
              onChange={(v) => set('credit_account_id', v ?? '')}
              options={allAccounts.options}
              error={errs.credit_account_id}
            />
            {f.mode === 'opening' && (
              <DateInput label={t('assets.f.openingAsOf')} disabled={fin} value={f.opening_as_of} onChange={(v) => set('opening_as_of', v)} min={f.acquisition_date || undefined} error={errs.opening_as_of} />
            )}
          </Row>
        )}
        {f.mode === 'opening' && (
          <Row>
            <MoneyInput label={t('assets.f.openingAccum')} disabled={fin} value={f.opening_accumulated} onChange={(v) => set('opening_accumulated', v)} error={errs.opening_accumulated} />
            <MoneyInput label={t('assets.f.openingFiscalAccum')} disabled={fin} value={f.opening_fiscal_accumulated} onChange={(v) => set('opening_fiscal_accumulated', v)} error={errs.opening_fiscal_accumulated} />
          </Row>
        )}
      </Section>

      <div className="flex justify-end gap-2">
        {asset ? (
          <Link to="/b/$businessId/assets/$assetId" params={{ businessId, assetId: asset.id }} className={buttonClasses({ variant: 'ghost' })}>
            {t('common.cancel')}
          </Link>
        ) : (
          <Link to="/b/$businessId/assets" params={{ businessId }} className={buttonClasses({ variant: 'ghost' })}>
            {t('common.cancel')}
          </Link>
        )}
        <SaveButton label={t('common.save')} loading={save.isPending} onClick={submit} />
      </div>
    </div>
  )
}
