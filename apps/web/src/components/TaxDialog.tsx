import { useEffect, useMemo, useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Button, Checkbox, Combobox, DateInput, Dialog, Select, TextField, Textarea } from '@notulen/ui'
import { api, biz, isApiError } from '../lib/api'
import { dateOnly } from '../lib/dates'
import { useAccountOptions } from '../lib/ledger'
import { useSave } from '../lib/mutation'
import { formatRate, isVAT, TAX_KINDS, taxKeys, usePphObjectCodes, type Tax, type TaxInput, type TaxKind } from '../lib/tax'
import type { AccountRow } from '../lib/types'

const postable = (a: AccountRow) => !a.is_header

function emptyTax(): TaxInput {
  return {
    code: '',
    name: '',
    kind: 'PPN',
    rate: '12',
    is_withholding: false,
    other_base_num: 11,
    other_base_den: 12,
    sales_account_id: null,
    purchase_account_id: null,
    pph_object_code: '',
    effective_from: '',
    effective_to: '',
    description: '',
    is_archived: false,
  }
}

export function taxToInput(x: Tax): TaxInput {
  return {
    code: x.code,
    name: x.name,
    kind: x.kind,
    rate: x.rate,
    is_withholding: x.is_withholding,
    other_base_num: x.other_base_num,
    other_base_den: x.other_base_den,
    sales_account_id: x.sales_account_id,
    purchase_account_id: x.purchase_account_id,
    pph_object_code: x.pph_object_code,
    effective_from: dateOnly(x.effective_from),
    effective_to: dateOnly(x.effective_to),
    description: x.description,
    is_archived: x.is_archived,
  }
}

/** Create or edit a tax. */
export function TaxDialog({ businessId, open, onClose, tax, canDelete }: { businessId: string; open: boolean; onClose: () => void; tax: Tax | null; canDelete: boolean }) {
  const t = useT()
  const { locale } = useLocale()
  const [f, setF] = useState<TaxInput>(emptyTax)
  useEffect(() => {
    if (open) setF(tax ? taxToInput(tax) : emptyTax())
  }, [open, tax])
  const set = <K extends keyof TaxInput>(k: K, v: TaxInput[K]) => setF((x) => ({ ...x, [k]: v }))
  const vat = isVAT(f.kind)

  const accounts = useAccountOptions(businessId, postable)
  const objectCodes = usePphObjectCodes(businessId)
  const objectOptions = useMemo(
    () => (objectCodes.data ?? []).filter((o) => o.kind === f.kind).map((o) => ({ value: o.code, label: `${o.code} · ${o.name}`, hint: formatRate(o.rate, locale) })),
    [objectCodes.data, f.kind, locale],
  )

  const done = () => onClose()
  const create = useSave({
    mutationFn: (v: TaxInput, ctx) => api.post<Tax>(biz(businessId, '/taxes'), v, ctx),
    invalidate: () => [taxKeys.all(businessId)],
    success: 'tax.saved',
    quietCodes: ['code_taken'],
    onSuccess: done,
  })
  const update = useSave({
    mutationFn: (v: TaxInput) => api.put<Tax>(biz(businessId, `/taxes/${tax!.id}`), v),
    invalidate: () => [taxKeys.all(businessId)],
    success: 'tax.saved',
    quietCodes: ['code_taken'],
    onSuccess: done,
  })
  const remove = useSave({
    mutationFn: () => api.delete(biz(businessId, `/taxes/${tax!.id}`)),
    invalidate: () => [taxKeys.all(businessId), taxKeys.groups(businessId)],
    success: 'tax.deleted',
    quietCodes: ['tax_in_use'],
    onSuccess: done,
  })
  const save = tax ? update : create
  const errs = save.fieldErrors
  const codeTaken = isApiError(save.error) && save.error.code === 'code_taken'
  const inUse = isApiError(remove.error) && remove.error.code === 'tax_in_use'

  const changeKind = (k: TaxKind) =>
    setF((x) => ({
      ...x,
      kind: k,
      // PPh is usually withheld by the buyer; VAT never is.
      is_withholding: isVAT(k) ? false : isVAT(x.kind) ? true : x.is_withholding,
      pph_object_code: isVAT(k) ? '' : x.pph_object_code,
      other_base_num: k === 'PPN' ? x.other_base_num : 0,
      other_base_den: k === 'PPN' ? x.other_base_den : 0,
    }))

  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={tax ? t('tax.edit') : t('tax.new')}
      footer={
        <>
          {tax && canDelete && !tax.in_use && (
            <Button variant="ghost" className="mr-auto !text-negative" label={t('common.delete')} loading={remove.isPending} onClick={() => remove.mutate()} />
          )}
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} onClick={() => save.mutate(f)} />
        </>
      }
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate(f)
        }}
      >
        {inUse && <p className="rounded-[8px] bg-negative/10 px-3 py-2 text-[13px] text-negative">{t('error.tax_in_use')}</p>}
        {!inUse && tax?.in_use && canDelete && !tax.is_archived && <p className="text-[12px] leading-4 text-ink-faint">{t('error.tax_in_use')}</p>}
        <div className="grid grid-cols-[160px_1fr] gap-3">
          <TextField label={t('tax.code')} value={f.code} onChange={(e) => set('code', e.target.value)} error={errs.code ?? (codeTaken ? t('error.code_taken') : undefined)} autoFocus />
          <TextField label={t('tax.name')} value={f.name} onChange={(e) => set('name', e.target.value)} error={errs.name} />
        </div>
        <div className="grid grid-cols-2 gap-3">
          <Select<TaxKind> label={t('tax.kind')} value={f.kind} onChange={changeKind} options={TAX_KINDS.map((k) => ({ value: k, label: t(`tax.kind.${k}`) }))} error={errs.kind} />
          <TextField
            label={t('tax.rate')}
            numeric
            inputMode="decimal"
            value={f.rate}
            onChange={(e) => set('rate', e.target.value.replace(',', '.').replace(/[^\d.]/g, ''))}
            end={<span className="text-[13px] text-ink-faint">%</span>}
            error={errs.rate}
          />
        </div>
        <Checkbox
          checked={f.is_withholding}
          disabled={vat}
          onChange={(v) => set('is_withholding', v)}
          label={t('tax.withholding')}
          description={vat ? t('tax.withholding.vat') : t('tax.withholding.help')}
        />
        {errs.is_withholding && <p className="text-[12px] text-negative">{errs.is_withholding}</p>}
        {f.kind === 'PPN' && (
          <div className="flex flex-col gap-1.5">
            <div className="grid grid-cols-[1fr_auto_1fr] items-end gap-2">
              <TextField
                label={t('tax.otherBase')}
                numeric
                inputMode="numeric"
                value={f.other_base_num ? String(f.other_base_num) : ''}
                onChange={(e) => set('other_base_num', Number(e.target.value.replace(/\D/g, '')) || 0)}
                error={errs.other_base_num}
              />
              <span className="pb-2 text-ink-faint">/</span>
              <TextField
                aria-label={t('tax.otherBase.den')}
                numeric
                inputMode="numeric"
                value={f.other_base_den ? String(f.other_base_den) : ''}
                onChange={(e) => set('other_base_den', Number(e.target.value.replace(/\D/g, '')) || 0)}
              />
            </div>
            <p className="text-[12px] leading-4 text-ink-dim">{t('tax.otherBase.help')}</p>
          </div>
        )}
        {!vat && (
          <Combobox
            label={t('tax.pphObject')}
            value={f.pph_object_code || null}
            onChange={(v) => set('pph_object_code', v ?? '')}
            options={objectOptions}
            placeholder={t('tax.pphObject.none')}
            error={errs.pph_object_code}
          />
        )}
        <div className="grid grid-cols-2 gap-3">
          <Combobox
            label={t('tax.salesAccount')}
            value={f.sales_account_id}
            onChange={(v) => set('sales_account_id', v)}
            options={accounts.options}
            placeholder={t('tax.account.default')}
            error={errs.sales_account_id}
          />
          <Combobox
            label={t('tax.purchaseAccount')}
            value={f.purchase_account_id}
            onChange={(v) => set('purchase_account_id', v)}
            options={accounts.options}
            placeholder={t('tax.account.default')}
            error={errs.purchase_account_id}
          />
        </div>
        {(f.sales_account_id || f.purchase_account_id) && (
          <button type="button" className="-mt-2 self-start text-[12px] text-ink-dim hover:text-ink" onClick={() => setF((x) => ({ ...x, sales_account_id: null, purchase_account_id: null }))}>
            {t('tax.account.reset')}
          </button>
        )}
        <div className="grid grid-cols-2 gap-3">
          <DateInput label={t('tax.effectiveFrom')} value={f.effective_from} onChange={(v) => set('effective_from', v)} error={errs.effective_from} />
          <DateInput label={t('tax.effectiveTo')} value={f.effective_to} onChange={(v) => set('effective_to', v)} error={errs.effective_to} helper={t('tax.effectiveTo.help')} />
        </div>
        <Textarea label={t('tax.description')} rows={2} value={f.description} onChange={(e) => set('description', e.target.value)} />
        {tax && <Checkbox checked={f.is_archived} onChange={(v) => set('is_archived', v)} label={t('tax.archive')} description={t('tax.archive.help')} />}
        <button type="submit" className="hidden" />
      </form>
    </Dialog>
  )
}
