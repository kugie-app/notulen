import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import type { SelectOption } from '@notulen/ui'
import { api, biz } from './api'

// Tax master (PRO-1996): taxes, tax groups, reference codes and the calculator.

export type TaxKind = 'PPN' | 'PPNBM' | 'PPH21' | 'PPH22' | 'PPH23' | 'PPH4_2' | 'PPH15' | 'PPH26'
export const TAX_KINDS: TaxKind[] = ['PPN', 'PPNBM', 'PPH21', 'PPH22', 'PPH23', 'PPH4_2', 'PPH15', 'PPH26']
export const isVAT = (k: string) => k === 'PPN' || k === 'PPNBM'

export interface Tax {
  id: string
  business_id: string
  code: string
  name: string
  kind: TaxKind
  /** Percent, e.g. "12" */
  rate: string
  is_withholding: boolean
  other_base_num: number
  other_base_den: number
  sales_account_key: string
  sales_account_id: string | null
  purchase_account_key: string
  purchase_account_id: string | null
  pph_object_code: string
  pph_object_name: string
  effective_from: string | null
  effective_to: string | null
  description: string
  is_archived: boolean
  created_at: string
  updated_at: string
  /** Referenced by a group, item, document or withholding: it can only be archived, not deleted. */
  in_use: boolean
}

/** Body of POST and PUT /taxes. Dates are YYYY-MM-DD or "" for none. */
export interface TaxInput {
  code: string
  name: string
  kind: TaxKind
  rate: string
  is_withholding: boolean
  other_base_num: number
  other_base_den: number
  sales_account_id: string | null
  purchase_account_id: string | null
  pph_object_code: string
  effective_from: string
  effective_to: string
  description: string
  is_archived: boolean
}

export interface TaxGroup {
  id: string
  business_id: string
  code: string
  name: string
  tax_ids: string[]
  is_archived: boolean
  created_at: string
  updated_at: string
}

export interface TransactionCode {
  code: string
  label: string
  label_en: string
  uses_other_base: boolean
  ppn_not_collected: boolean
}

export interface TransactionCodes {
  codes: TransactionCode[]
  sales_transaction_types: string[]
  purchase_transaction_types: string[]
}

export interface PphObjectCode {
  code: string
  kind: TaxKind
  name: string
  rate: string
  self_deposit?: boolean
}

export interface CalcDiscount {
  percent: string
  amount: string
}

export interface CalcLine {
  qty: string
  unit_price: string
  discount: CalcDiscount
  tax_ids: string[]
  tax_group_id: string | null
}

export interface CalcRequest {
  date: string
  prices_include_tax: boolean
  transaction_code: string
  discount: CalcDiscount
  lines: CalcLine[]
}

export interface TaxAmount {
  tax_id: string
  code: string
  kind: TaxKind
  rate: string
  is_withholding: boolean
  base: string
  other_base: string
  amount: string
}

export interface CalcLineResult {
  gross: string
  line_discount: string
  doc_discount: string
  net: string
  dpp: string
  other_dpp: string
  ppn: string
  ppnbm: string
  withholding: string
  total: string
  taxes: TaxAmount[] | null
}

export interface CalcResult {
  lines: CalcLineResult[]
  subtotal: string
  discount: string
  dpp: string
  other_dpp: string
  ppn: string
  ppnbm: string
  total: string
  withholding: string
  amount_due: string
  rounding: string
  ppn_not_collected: boolean
  taxes: TaxAmount[] | null
}

export const taxKeys = {
  taxes: (id: string, archived = false) => ['biz', id, 'taxes', archived ? 'all' : 'active'] as const,
  all: (id: string) => ['biz', id, 'taxes'] as const,
  groups: (id: string) => ['biz', id, 'tax-groups'] as const,
  codes: ['tax', 'transaction-codes'] as const,
  objectCodes: ['tax', 'pph-object-codes'] as const,
}

export const useTaxes = (businessId: string, archived = false) =>
  useQuery({ queryKey: taxKeys.taxes(businessId, archived), queryFn: ({ signal }) => api.get<Tax[]>(biz(businessId, '/taxes'), { archived: archived ? 'true' : undefined }, signal) })

export const useTaxGroups = (businessId: string) =>
  useQuery({ queryKey: taxKeys.groups(businessId), queryFn: ({ signal }) => api.get<TaxGroup[]>(biz(businessId, '/tax-groups'), { archived: 'true' }, signal) })

/** Codes 01–10 and the Coretax document types. Static on the server, so cached long. */
export const useTransactionCodes = (businessId: string) =>
  useQuery({ queryKey: taxKeys.codes, queryFn: ({ signal }) => api.get<TransactionCodes>(biz(businessId, '/tax/transaction-codes'), undefined, signal), staleTime: Infinity })

export const usePphObjectCodes = (businessId: string) =>
  useQuery({ queryKey: taxKeys.objectCodes, queryFn: ({ signal }) => api.get<PphObjectCode[]>(biz(businessId, '/tax/pph-object-codes'), undefined, signal), staleTime: Infinity })

/** Picker options for active taxes: "PPN 12%" with the code as hint. */
export function useTaxOptions(businessId: string, filter?: (t: Tax) => boolean): { options: SelectOption[]; byId: Map<string, Tax> } {
  const q = useTaxes(businessId)
  return useMemo(() => {
    const rows = q.data ?? []
    return {
      options: rows.filter((t) => !filter || filter(t)).map((t) => ({ value: t.id, label: t.name, hint: t.code })),
      byId: new Map(rows.map((t) => [t.id, t])),
    }
  }, [q.data, filter])
}

/** "12" → "12%", "0.5" → "0,5%" (id) / "0.5%" (en). */
export function formatRate(rate: string, locale: 'id' | 'en' = 'id'): string {
  const clean = rate.includes('.') ? rate.replace(/0+$/, '').replace(/\.$/, '') : rate
  return (locale === 'id' ? clean.replace('.', ',') : clean) + '%'
}
