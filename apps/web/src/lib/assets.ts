import { useQuery } from '@tanstack/react-query'
import { api, biz } from './api'

// Fixed assets (PRO-2000): register, two depreciation books, disposal.

export type AssetStatus = 'active' | 'disposed' | 'fully_depreciated'
export type DepMethod = 'straight_line' | 'declining_balance' | 'none'
export type AcquisitionMode = 'paid_elsewhere' | 'credit'

export interface FiscalGroup {
  key: string
  label: string
  label_en: string
  years: number
  straight_line_rate: string
  declining_balance_rate: string
  building: boolean
  depreciable: boolean
}

export interface AssetCategory {
  id: string
  business_id: string
  name: string
  asset_account_id: string | null
  accumulated_account_id: string | null
  expense_account_id: string | null
  method: DepMethod
  useful_life_months: number
  fiscal_group: string
  fiscal_method: DepMethod
  is_archived: boolean
  created_at: string
  updated_at: string
  /** Assets using this category (it can't be deleted while used) */
  usage_count: number
}

/** GET /assets rows and GET /assets/{id}: the asset with accumulated depreciation and book value. */
export interface Asset {
  id: string
  business_id: string
  number: string
  name: string
  category_id: string | null
  acquisition_date: string
  cost: string
  residual_value: string
  quantity: string
  location: string
  contact_id: string | null
  description: string
  depreciation_start: string
  status: AssetStatus
  asset_account_id: string
  accumulated_account_id: string
  expense_account_id: string
  method: DepMethod
  useful_life_months: number
  switch_to_straight_line: boolean
  fiscal_group: string
  fiscal_method: DepMethod
  acquisition_mode: AcquisitionMode
  credit_account_id: string | null
  opening_as_of: string | null
  opening_accumulated: string
  opening_fiscal_accumulated: string
  disposal_date: string | null
  disposal_type: 'sale' | 'write_off' | null
  disposal_proceeds: string
  disposal_account_id: string | null
  disposal_contact_id: string | null
  disposal_gain_loss: string
  created_at: string
  updated_at: string
  accumulated_depreciation: string
  book_value: string
}

/** GET /assets/{id}: the asset with display names and whether depreciation is posted (which locks its figures). */
export interface AssetDetail extends Asset {
  has_posted_depreciation: boolean
  category_name: string
  contact_name: string
  asset_account_name: string
  accumulated_account_name: string
  expense_account_name: string
  credit_account_name: string
  disposal_account_name: string
  disposal_contact_name: string
}

/** Asset counts per status (before the status filter) from GET /assets?with_counts=1. */
export interface AssetCounts {
  all: number
  active: number
  disposed: number
  fully_depreciated: number
}

export interface AssetPage {
  rows: Asset[]
  total: number
  counts: AssetCounts
}

export const ASSET_PAGE = 50

/** Body of POST and PATCH /assets. Every field is optional on PATCH. Dates YYYY-MM-DD. */
export interface AssetInput {
  name?: string
  category_id?: string | null
  acquisition_date?: string
  cost?: string
  residual_value?: string
  quantity?: string
  location?: string
  contact_id?: string | null
  description?: string
  depreciation_start?: string
  asset_account_id?: string
  accumulated_account_id?: string
  expense_account_id?: string
  method?: DepMethod
  useful_life_months?: number
  switch_to_straight_line?: boolean
  fiscal_group?: string
  fiscal_method?: DepMethod
  acquisition_mode?: AcquisitionMode
  credit_account_id?: string | null
  /** "" clears the opening date */
  opening_as_of?: string | null
  opening_accumulated?: string
  opening_fiscal_accumulated?: string
}

export interface ScheduleRow {
  /** YYYY-MM */
  month: string
  amount: string
  accumulated: string
  book_value: string
}

export interface AssetSchedule {
  asset: Asset
  commercial: Array<ScheduleRow & { posted: boolean }>
  fiscal: ScheduleRow[]
  fiscal_year_start: number
}

export interface DueAsset {
  asset_id: string
  number: string
  name: string
  from: string
  months: number
  amount: string
  /** The first month due is on or before the lock date: running it would be refused. */
  locked: boolean
}

export interface DueResponse {
  through: string
  assets: DueAsset[] | null
}

export interface RunResult {
  through: string
  posted: Array<{ asset_id: string; number: string; month: string; amount: string; entry_id: string | null }> | null
  total: string
  skipped?: Array<{ asset_id: string; number: string; from: string }> | null
}

export interface DisposalInput {
  date: string
  type: 'sale' | 'write_off'
  proceeds: string
  account_id: string | null
  contact_id: string | null
}

export const assetKeys = {
  all: (id: string) => ['biz', id, 'assets'] as const,
  list: (id: string, status: string) => ['biz', id, 'assets', 'list', status] as const,
  page: (id: string, filter: { q?: string; status?: string; page: number }) => ['biz', id, 'assets', 'page', filter] as const,
  one: (id: string, assetId: string) => ['biz', id, 'assets', 'one', assetId] as const,
  schedule: (id: string, assetId: string) => ['biz', id, 'assets', 'schedule', assetId] as const,
  categories: (id: string) => ['biz', id, 'assets', 'categories'] as const,
  due: (id: string, through: string) => ['biz', id, 'assets', 'due', through] as const,
  fiscalGroups: ['fiscal-asset-groups'] as const,
}

export const useAssets = (businessId: string, status = '') =>
  useQuery({ queryKey: assetKeys.list(businessId, status), queryFn: ({ signal }) => api.get<Asset[]>(biz(businessId, '/assets'), { status: status || undefined }, signal) })

/** A page of the asset register with search and per-status counts. */
export const useAssetPage = (businessId: string, filter: { q?: string; status?: string; page: number }) =>
  useQuery({
    queryKey: assetKeys.page(businessId, { ...filter, q: filter.q?.trim() || undefined, status: filter.status || undefined }),
    queryFn: ({ signal }) =>
      api.get<AssetPage>(
        biz(businessId, '/assets'),
        { q: filter.q?.trim() || undefined, status: filter.status || undefined, limit: ASSET_PAGE, offset: filter.page * ASSET_PAGE, with_counts: 1 },
        signal,
      ),
    placeholderData: (prev) => prev,
  })

export const useAsset = (businessId: string, assetId: string) =>
  useQuery({ queryKey: assetKeys.one(businessId, assetId), queryFn: ({ signal }) => api.get<AssetDetail>(biz(businessId, `/assets/${assetId}`), undefined, signal) })

export const useAssetSchedule = (businessId: string, assetId: string) =>
  useQuery({ queryKey: assetKeys.schedule(businessId, assetId), queryFn: ({ signal }) => api.get<AssetSchedule>(biz(businessId, `/assets/${assetId}/schedule`), undefined, signal) })

export const useAssetCategories = (businessId: string) =>
  useQuery({ queryKey: assetKeys.categories(businessId), queryFn: ({ signal }) => api.get<AssetCategory[]>(biz(businessId, '/asset-categories'), undefined, signal) })

/** Assets with depreciation not yet posted through month (YYYY-MM; "" = this month). */
export const useDepreciationDue = (businessId: string, through = '', enabled = true) =>
  useQuery({ queryKey: assetKeys.due(businessId, through), queryFn: ({ signal }) => api.get<DueResponse>(biz(businessId, '/assets/depreciation/due'), { through: through || undefined }, signal), enabled })

export const useFiscalGroups = (businessId: string) =>
  useQuery({ queryKey: assetKeys.fiscalGroups, queryFn: ({ signal }) => api.get<FiscalGroup[]>(biz(businessId, '/fiscal-asset-groups'), undefined, signal), staleTime: Infinity })

// ---- form helpers ----

/** The three ways the form records how an asset was acquired. */
export type AcquisitionUiMode = 'paid' | 'credit' | 'opening'

/** The form's state: every field as typed (strings), '' for unset. */
export interface AssetForm {
  name: string
  category_id: string
  acquisition_date: string
  depreciation_start: string
  cost: string
  residual_value: string
  quantity: string
  location: string
  contact_id: string
  description: string
  method: DepMethod
  useful_life_months: string
  switch_to_straight_line: boolean
  fiscal_group: string
  fiscal_method: DepMethod
  asset_account_id: string
  accumulated_account_id: string
  expense_account_id: string
  mode: AcquisitionUiMode
  credit_account_id: string
  opening_as_of: string
  opening_accumulated: string
  opening_fiscal_accumulated: string
}

export const NIL_UUID = '00000000-0000-0000-0000-000000000000'

export function blankAssetForm(today: string): AssetForm {
  return {
    name: '',
    category_id: '',
    acquisition_date: today,
    depreciation_start: '',
    cost: '',
    residual_value: '',
    quantity: '1',
    location: '',
    contact_id: '',
    description: '',
    method: 'straight_line',
    useful_life_months: '48',
    switch_to_straight_line: true,
    fiscal_group: 'kelompok_1',
    fiscal_method: 'straight_line',
    asset_account_id: '',
    accumulated_account_id: '',
    expense_account_id: '',
    mode: 'paid',
    credit_account_id: '',
    opening_as_of: '',
    opening_accumulated: '',
    opening_fiscal_accumulated: '',
  }
}

const day = (v: string | null | undefined) => (v ? v.slice(0, 10) : '')
const amt = (v: string | null | undefined) => (v && Number(v) !== 0 ? v : '')

/** How the form shows an asset's acquisition: opening if it has an opening date, else by acquisition_mode. */
export function uiModeOf(a: Pick<Asset, 'acquisition_mode' | 'opening_as_of'>): AcquisitionUiMode {
  if (a.opening_as_of) return 'opening'
  return a.acquisition_mode === 'credit' ? 'credit' : 'paid'
}

export function assetToForm(a: Asset): AssetForm {
  return {
    name: a.name,
    category_id: a.category_id ?? '',
    acquisition_date: day(a.acquisition_date),
    depreciation_start: day(a.depreciation_start),
    cost: a.cost,
    residual_value: amt(a.residual_value),
    quantity: a.quantity,
    location: a.location,
    contact_id: a.contact_id ?? '',
    description: a.description,
    method: a.method,
    useful_life_months: String(a.useful_life_months),
    switch_to_straight_line: a.switch_to_straight_line,
    fiscal_group: a.fiscal_group,
    fiscal_method: a.fiscal_method,
    asset_account_id: a.asset_account_id,
    accumulated_account_id: a.accumulated_account_id,
    expense_account_id: a.expense_account_id,
    mode: uiModeOf(a),
    credit_account_id: a.credit_account_id ?? '',
    opening_as_of: day(a.opening_as_of),
    opening_accumulated: amt(a.opening_accumulated),
    opening_fiscal_accumulated: amt(a.opening_fiscal_accumulated),
  }
}

/** Applies a category's defaults (method, life, fiscal group/method, accounts) to the form. */
export function applyCategory(f: AssetForm, c: AssetCategory): AssetForm {
  return {
    ...f,
    category_id: c.id,
    method: c.method,
    useful_life_months: String(c.useful_life_months),
    fiscal_group: c.fiscal_group,
    fiscal_method: c.fiscal_method,
    asset_account_id: c.asset_account_id ?? '',
    accumulated_account_id: c.accumulated_account_id ?? '',
    expense_account_id: c.expense_account_id ?? '',
  }
}

/**
 * The request body for the form. Empty accounts are left out so the server
 * uses the category or account-mapping defaults. "Saldo awal" is a credit
 * acquisition against the opening-balance equity account with the opening
 * accumulated depreciation; the other modes clear the opening figures.
 */
export function formToInput(f: AssetForm): AssetInput {
  const opening = f.mode === 'opening'
  const credit = f.mode !== 'paid'
  const out: AssetInput = {
    name: f.name.trim(),
    acquisition_date: f.acquisition_date,
    depreciation_start: f.depreciation_start || f.acquisition_date,
    cost: f.cost || '0',
    residual_value: f.residual_value || '0',
    quantity: f.quantity || '1',
    location: f.location,
    contact_id: f.contact_id || null,
    description: f.description,
    method: f.method,
    useful_life_months: f.method === 'none' ? 0 : Number(f.useful_life_months) || 0,
    switch_to_straight_line: f.switch_to_straight_line,
    fiscal_group: f.fiscal_group,
    fiscal_method: f.fiscal_method,
    acquisition_mode: credit ? 'credit' : 'paid_elsewhere',
    credit_account_id: credit && f.credit_account_id ? f.credit_account_id : null,
    opening_as_of: opening ? f.opening_as_of || null : '',
    opening_accumulated: opening ? f.opening_accumulated || '0' : '0',
    opening_fiscal_accumulated: opening ? f.opening_fiscal_accumulated || '0' : '0',
  }
  if (f.category_id) out.category_id = f.category_id
  if (f.asset_account_id) out.asset_account_id = f.asset_account_id
  if (f.accumulated_account_id) out.accumulated_account_id = f.accumulated_account_id
  if (f.expense_account_id) out.expense_account_id = f.expense_account_id
  return out
}

const sameAmount = (a: unknown, b: unknown) => typeof a === 'string' && typeof b === 'string' && /^-?\d+(\.\d+)?$/.test(a) && /^-?\d+(\.\d+)?$/.test(b) && Number(a) === Number(b)

/**
 * The PATCH body for an edit: only fields that changed. A cleared contact or
 * credit account is sent as the nil UUID, which the API reads as "remove".
 */
export function diffInput(before: AssetInput, after: AssetInput): AssetInput {
  const out: Record<string, unknown> = {}
  const keys = new Set([...Object.keys(before), ...Object.keys(after)]) as Set<keyof AssetInput>
  for (const k of keys) {
    const a = before[k]
    const b = after[k]
    if (a === b || sameAmount(a, b) || b === undefined) continue
    if ((k === 'contact_id' || k === 'credit_account_id') && b === null) out[k] = NIL_UUID
    else out[k] = b
  }
  return out as AssetInput
}

// ---- schedules ----

export interface MergedScheduleRow {
  month: string
  commercial: (ScheduleRow & { posted: boolean }) | null
  fiscal: ScheduleRow | null
  /** First calendar year of the fiscal year the month falls in */
  fiscalYear: number
}

/** The first calendar year of the fiscal year containing month (YYYY-MM), for a fiscal year starting in fyStart (1–12). */
export function fiscalYearOf(month: string, fyStart: number): number {
  const y = Number(month.slice(0, 4))
  const m = Number(month.slice(5, 7))
  return m >= (fyStart || 1) ? y : y - 1
}

/** "2026" for a calendar fiscal year, "2026/2027" otherwise. */
export function fiscalYearLabel(year: number, fyStart: number): string {
  return (fyStart || 1) === 1 ? String(year) : `${year}/${year + 1}`
}

/** Lines the commercial and fiscal books up by month, in month order. */
export function mergeSchedules(s: Pick<AssetSchedule, 'commercial' | 'fiscal' | 'fiscal_year_start'>): MergedScheduleRow[] {
  const byMonth = new Map<string, MergedScheduleRow>()
  const get = (month: string) => {
    let r = byMonth.get(month)
    if (!r) {
      r = { month, commercial: null, fiscal: null, fiscalYear: fiscalYearOf(month, s.fiscal_year_start) }
      byMonth.set(month, r)
    }
    return r
  }
  for (const c of s.commercial ?? []) get(c.month).commercial = c
  for (const f of s.fiscal ?? []) get(f.month).fiscal = f
  return [...byMonth.values()].sort((a, b) => a.month.localeCompare(b.month))
}

/** The current month as YYYY-MM. */
export function thisMonth(d = new Date()): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`
}
