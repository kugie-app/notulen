import { useMemo } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { MoneyInput, Select } from '@notulen/ui'
import { pphAmount } from '../../lib/purchases'
import { formatRate, useTaxes, type Tax } from '../../lib/tax'

/** Taxes that can be withheld from a supplier when paying. */
export function usePphTaxes(businessId: string) {
  const taxes = useTaxes(businessId)
  return useMemo(() => {
    const list = (taxes.data ?? []).filter((x) => x.is_withholding && !x.is_archived)
    return { list, byId: new Map(list.map((x) => [x.id, x])) }
  }, [taxes.data])
}

export interface PphDraft {
  taxId: string
  base: string
}

export const NO_PPH: PphDraft = { taxId: '', base: '' }

export function pphOf(d: PphDraft | undefined, byId: Map<string, Tax>): string {
  const tax = d?.taxId ? byId.get(d.taxId) : undefined
  return tax ? pphAmount(d?.base ?? '', tax.rate) : '0'
}

/** The withholdings of one allocation, as POST /purchase-payments takes them. */
export const pphPayload = (d: PphDraft | undefined) => (d?.taxId ? [{ tax_id: d.taxId, base: d.base || '0' }] : [])

/** Pick the PPh to withhold with a payment and what it is calculated on. */
export function PphFields({
  taxes,
  value,
  defaultBase,
  onChange,
  taxError,
  baseError,
}: {
  taxes: Tax[]
  value: PphDraft
  /** The bill's DPP; empty for an opening bill */
  defaultBase: string
  onChange: (v: PphDraft) => void
  taxError?: string
  baseError?: string
}) {
  const t = useT()
  const { locale } = useLocale()
  const options = [{ value: '', label: t('purchases.pph.none') }, ...taxes.map((x) => ({ value: x.id, label: x.name, hint: formatRate(x.rate, locale) }))]
  return (
    <div className="flex flex-wrap gap-3">
      <Select className="min-w-[180px] flex-[2]" label={t('purchases.pph.label')} value={value.taxId} onChange={(id) => onChange({ taxId: id, base: id ? value.base || defaultBase : '' })} options={options} error={taxError} />
      {value.taxId && <MoneyInput className="min-w-[130px] flex-1" label={t('purchases.pph.base')} value={value.base} onChange={(base) => onChange({ ...value, base })} error={baseError} />}
    </div>
  )
}
