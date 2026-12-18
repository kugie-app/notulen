import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import type { SelectOption } from '@notulen/ui'
import { api, biz } from './api'

// Items (PRO-1997) and inventory (PRO-2003).

export type ItemType = 'inventory' | 'non_inventory' | 'service'
export const ITEM_TYPES: ItemType[] = ['inventory', 'non_inventory', 'service']
export type CostingMethod = 'average' | 'fifo'
export type CoretaxKind = 'goods' | 'service'

export interface Unit {
  id: string
  business_id: string
  code: string
  name: string
  is_archived: boolean
  /** DJP unit code for the Coretax XML, e.g. "UM.0021"; null when not mapped. */
  coretax_unit_code: string | null
  created_at: string
}

/** A DJP unit of measure (GET /units/coretax-codes). */
export interface CoretaxUnit {
  code: string
  name: string
}

/** Archived filter of the master lists: ?archived=0 (active), 1 (archived) or all. */
export type ArchivedFilter = 'active' | 'archived' | 'all'
export const archivedParam = (f: ArchivedFilter): string => (f === 'active' ? '0' : f === 'archived' ? '1' : 'all')

export interface ItemCategory {
  id: string
  business_id: string
  name: string
  is_archived: boolean
  created_at: string
}

/** A secondary unit of an item: 1 unit = factor × base unit. */
export interface ItemUnit {
  item_id: string
  business_id: string
  unit_id: string
  factor: string
  sell_price: string | null
  unit_code: string
  unit_name: string
}

export interface Item {
  id: string
  business_id: string
  code: string
  name: string
  description: string
  type: ItemType
  category_id: string | null
  unit_id: string | null
  sku: string
  barcode: string
  sell_price: string
  buy_price: string
  sales_tax_id: string | null
  purchase_tax_id: string | null
  coretax_code: string
  coretax_kind: CoretaxKind
  income_account_id: string | null
  expense_account_id: string | null
  inventory_account_id: string | null
  cogs_account_id: string | null
  costing_method: CostingMethod
  track_stock: boolean
  min_stock: string
  is_archived: boolean
  created_at: string
  updated_at: string
}

/** GET /items/{id} and the answer of POST/PUT /items. */
export interface ItemView extends Item {
  units: ItemUnit[] | null
}

export interface ItemUnitInput {
  unit_id: string
  factor: string
  sell_price: string | null
}

/** Body of POST and PUT /items. */
export interface ItemInput {
  code: string
  name: string
  description: string
  type: ItemType
  category_id: string | null
  unit_id: string | null
  units: ItemUnitInput[]
  sku: string
  barcode: string
  sell_price: string
  buy_price: string
  sales_tax_id: string | null
  purchase_tax_id: string | null
  coretax_code: string
  coretax_kind: CoretaxKind
  income_account_id: string | null
  expense_account_id: string | null
  inventory_account_id: string | null
  cogs_account_id: string | null
  costing_method: CostingMethod
  track_stock: boolean
  min_stock: string
  is_archived: boolean
}

export interface Warehouse {
  id: string
  business_id: string
  code: string
  name: string
  address: string
  is_default: boolean
  is_archived: boolean
  created_at: string
  updated_at: string
}

export interface StockRow {
  item_id: string
  item_code: string
  item_name: string
  warehouse_id: string
  warehouse_name: string
  qty: string
  value: string
  avg_cost: string
  min_stock: string
}

export interface StockOnHand {
  rows: StockRow[]
  total_value: string
}

export interface StockCardLine {
  move_id: string
  date: string
  warehouse_id: string
  source_type: string
  source_id: string
  source_number: string
  qty_in: string
  qty_out: string
  unit_cost: string
  /** Signed: positive in, negative out */
  value: string
  balance_qty: string
  balance_value: string
}

export interface StockCard {
  opening_qty: string
  opening_value: string
  closing_qty: string
  closing_value: string
  lines: StockCardLine[]
}

export interface LowStockRow {
  item_id: string
  code: string
  name: string
  qty: string
  min_stock: string
  /** Set with ?by_warehouse=1 */
  warehouse_id?: string
  warehouse_name?: string
}

/** A row of GET /stock-adjustments, /stock-transfers, /stock-counts. For transfers warehouse_* is the source. */
export interface StockDocRow {
  id: string
  number: string
  date: string
  status: string
  memo: string
  warehouse_id: string
  warehouse_name: string
  to_warehouse_id?: string
  to_warehouse_name?: string
  /** Value moved (signed for adjustments and counts) */
  total: string
  line_count: number
}

export interface StockDocPage {
  rows: StockDocRow[]
  total: number
}

/** A row of GET /stock-counts/{id}/book: an item's book quantity in the count's warehouse. */
export interface CountBookRow {
  item_id: string
  item_code: string
  item_name: string
  book_qty: string
  book_value: string
  on_count: boolean
}

export interface CountBook {
  date: string
  warehouse_id: string
  rows: CountBookRow[]
}

export interface AdjustmentLine {
  id?: string
  item_id: string
  /** Signed: positive adds stock, negative removes it */
  qty: string
  /** For additions; "0" uses the current cost */
  unit_cost: string
  total_cost?: string
  description: string
}

export interface Adjustment {
  id: string
  number: string
  date: string
  warehouse_id: string
  reason: string
  account_id: string | null
  memo: string
  /** posted | void */
  status: string
  lines: AdjustmentLine[]
}

export interface TransferLine {
  id?: string
  item_id: string
  qty: string
  total_cost?: string
  description: string
}

export interface Transfer {
  id: string
  number: string
  date: string
  from_warehouse_id: string
  to_warehouse_id: string
  received_date: string | null
  memo: string
  /** in_transit | received | void */
  status: string
  lines: TransferLine[]
}

export interface CountLine {
  id?: string
  item_id: string
  counted_qty: string
  book_qty?: string
  diff_qty?: string
  total_cost?: string
  description: string
}

export interface StockCount {
  id: string
  number: string
  date: string
  warehouse_id: string
  account_id: string | null
  memo: string
  /** draft | posted | void */
  status: string
  lines: CountLine[]
}

export const invKeys = {
  // Everything that moves with stock sits under 'inventory' so one invalidation refreshes it.
  all: (id: string) => ['biz', id, 'inventory'] as const,
  items: (id: string, filter: { type?: string; q?: string; archived?: boolean }) => ['biz', id, 'inventory', 'items', filter] as const,
  item: (id: string, itemId: string) => ['biz', id, 'inventory', 'item', itemId] as const,
  units: (id: string) => ['biz', id, 'inventory', 'units'] as const,
  master: (id: string, kind: string, archived: ArchivedFilter) => ['biz', id, 'inventory', 'master', kind, archived] as const,
  categories: (id: string) => ['biz', id, 'inventory', 'categories'] as const,
  warehouses: (id: string) => ['biz', id, 'inventory', 'warehouses'] as const,
  settings: (id: string) => ['biz', id, 'inventory', 'settings'] as const,
  stock: (id: string, filter: { item_id?: string; warehouse_id?: string }) => ['biz', id, 'inventory', 'stock', filter] as const,
  card: (id: string, itemId: string, warehouseId: string, from: string, to: string) => ['biz', id, 'inventory', 'card', itemId, warehouseId, from, to] as const,
  lowStock: (id: string, byWarehouse = false) => ['biz', id, 'inventory', 'low-stock', byWarehouse] as const,
  docs: (id: string, kind: StockDocKind, filter: StockDocFilter) => ['biz', id, 'inventory', 'docs', kind, filter] as const,
  book: (id: string, countId: string, date: string) => ['biz', id, 'inventory', 'count-book', countId, date] as const,
  doc: (id: string, kind: StockDocKind, docId: string) => ['biz', id, 'inventory', 'doc', kind, docId] as const,
}

export type StockDocKind = 'stock-adjustments' | 'stock-transfers' | 'stock-counts'

export const useItems = (businessId: string, filter: { type?: ItemType; q?: string; archived?: boolean } = {}) =>
  useQuery({
    queryKey: invKeys.items(businessId, { type: filter.type, q: filter.q?.trim() || undefined, archived: filter.archived }),
    queryFn: ({ signal }) =>
      api.get<ItemView[]>(biz(businessId, '/items'), { type: filter.type, q: filter.q?.trim() || undefined, archived: filter.archived ? 'true' : undefined, limit: 1000 }, signal),
    placeholderData: (prev) => prev,
  })

export const useItem = (businessId: string, itemId: string, enabled = true) =>
  useQuery({ queryKey: invKeys.item(businessId, itemId), queryFn: ({ signal }) => api.get<ItemView>(biz(businessId, `/items/${itemId}`), undefined, signal), enabled })

export const useUnits = (businessId: string) =>
  useQuery({ queryKey: invKeys.units(businessId), queryFn: ({ signal }) => api.get<Unit[]>(biz(businessId, '/units'), undefined, signal), staleTime: 60_000 })

export const useItemCategories = (businessId: string) =>
  useQuery({ queryKey: invKeys.categories(businessId), queryFn: ({ signal }) => api.get<ItemCategory[]>(biz(businessId, '/item-categories'), undefined, signal), staleTime: 60_000 })

export const useWarehouses = (businessId: string) =>
  useQuery({ queryKey: invKeys.warehouses(businessId), queryFn: ({ signal }) => api.get<Warehouse[]>(biz(businessId, '/warehouses'), undefined, signal), staleTime: 60_000 })

export const useStockOnHand = (businessId: string, filter: { item_id?: string; warehouse_id?: string } = {}) =>
  useQuery({ queryKey: invKeys.stock(businessId, filter), queryFn: ({ signal }) => api.get<StockOnHand>(biz(businessId, '/inventory/stock'), filter, signal) })

export const useStockCard = (businessId: string, itemId: string, warehouseId: string, from: string, to: string) =>
  useQuery({
    queryKey: invKeys.card(businessId, itemId, warehouseId, from, to),
    queryFn: ({ signal }) => api.get<StockCard>(biz(businessId, '/inventory/stock-card'), { item_id: itemId, warehouse_id: warehouseId || undefined, from, to }, signal),
    enabled: Boolean(itemId),
  })

export const useLowStock = (businessId: string, enabled = true, byWarehouse = false) =>
  useQuery({
    queryKey: invKeys.lowStock(businessId, byWarehouse),
    queryFn: ({ signal }) => api.get<LowStockRow[]>(biz(businessId, '/inventory/low-stock'), { by_warehouse: byWarehouse ? 1 : undefined }, signal),
    enabled,
  })

export const STOCK_DOC_PAGE = 50

export interface StockDocFilter {
  from: string
  to: string
  q?: string
  status?: string
  page?: number
}

/** A page of stock documents (server-side search, status filter and paging). */
export const useStockDocs = (businessId: string, kind: StockDocKind, f: StockDocFilter) =>
  useQuery({
    queryKey: invKeys.docs(businessId, kind, { ...f, q: f.q?.trim() || undefined }),
    queryFn: ({ signal }) =>
      api.get<StockDocPage>(
        biz(businessId, `/${kind}`),
        { from: f.from, to: f.to, q: f.q?.trim() || undefined, status: f.status || undefined, limit: STOCK_DOC_PAGE, offset: (f.page ?? 0) * STOCK_DOC_PAGE },
        signal,
      ),
    placeholderData: (prev) => prev,
  })

/** Book quantities for a stock count at the end of date. */
export const useCountBook = (businessId: string, countId: string, date: string, enabled = true) =>
  useQuery({
    queryKey: invKeys.book(businessId, countId, date),
    queryFn: ({ signal }) => api.get<CountBook>(biz(businessId, `/stock-counts/${countId}/book`), { date: date || undefined }, signal),
    enabled: enabled && Boolean(countId),
  })

/** Units, categories or warehouses with the server-side archived filter (settings lists). */
export const useMasterRows = <T,>(businessId: string, kind: 'units' | 'categories' | 'warehouses', archived: ArchivedFilter) =>
  useQuery({
    queryKey: invKeys.master(businessId, kind, archived),
    queryFn: ({ signal }) =>
      api.get<T[]>(biz(businessId, kind === 'units' ? '/units' : kind === 'categories' ? '/item-categories' : '/warehouses'), { archived: archivedParam(archived) }, signal),
    placeholderData: (prev) => prev,
  })

/** The DJP unit codes (static on the server). */
export const useCoretaxUnits = (businessId: string) =>
  useQuery({ queryKey: ['coretax-units'] as const, queryFn: ({ signal }) => api.get<CoretaxUnit[]>(biz(businessId, '/units/coretax-codes'), undefined, signal), staleTime: Infinity })

/** "Showing 51–100 of 230": the 1-based first and last row of a page. */
export function pageRange(page: number, size: number, total: number): { first: number; last: number; pages: number } {
  const pages = Math.max(1, Math.ceil(total / size))
  if (total === 0) return { first: 0, last: 0, pages }
  const first = page * size + 1
  return { first, last: Math.min(total, first + size - 1), pages }
}

export const useInventorySettings = (businessId: string) =>
  useQuery({ queryKey: invKeys.settings(businessId), queryFn: ({ signal }) => api.get<{ allow_negative_stock: boolean }>(biz(businessId, '/inventory/settings'), undefined, signal) })

/** Picker options for items. stockedOnly keeps items that move stock. */
export function useItemOptions(businessId: string, stockedOnly = false): { options: SelectOption[]; byId: Map<string, Item> } {
  const q = useItems(businessId)
  return useMemo(() => {
    const rows = (q.data ?? []).filter((i) => !stockedOnly || i.track_stock)
    return { options: rows.map((i) => ({ value: i.id, label: i.name, hint: i.code })), byId: new Map(rows.map((i) => [i.id, i])) }
  }, [q.data, stockedOnly])
}

/** Picker options for active warehouses, default first. */
export function useWarehouseOptions(businessId: string): { options: SelectOption[]; byId: Map<string, Warehouse>; defaultId: string | null } {
  const q = useWarehouses(businessId)
  return useMemo(() => {
    const rows = (q.data ?? []).filter((w) => !w.is_archived).sort((a, b) => Number(b.is_default) - Number(a.is_default) || a.code.localeCompare(b.code))
    return {
      options: rows.map((w) => ({ value: w.id, label: w.name, hint: w.code })),
      byId: new Map((q.data ?? []).map((w) => [w.id, w])),
      defaultId: rows.find((w) => w.is_default)?.id ?? rows[0]?.id ?? null,
    }
  }, [q.data])
}

export const useStockDoc = <T,>(businessId: string, kind: StockDocKind, docId: string) =>
  useQuery({ queryKey: invKeys.doc(businessId, kind, docId), queryFn: ({ signal }) => api.get<T>(biz(businessId, `/${kind}/${docId}`), undefined, signal) })

export type StockDocStatus = 'posted' | 'void' | 'in_transit' | 'received' | 'draft'
const statuses: StockDocStatus[] = ['posted', 'void', 'in_transit', 'received', 'draft']

/** Badge tone for a stock document status. */
export function docStatusTone(s: string): 'positive' | 'warning' | 'neutral' | 'faint' {
  switch (s) {
    case 'posted':
    case 'received':
      return 'positive'
    case 'in_transit':
      return 'warning'
    case 'void':
      return 'faint'
    default:
      return 'neutral'
  }
}

/** Status → i18n suffix (inventory.status.<key>); unknown statuses show as draft. */
export function docStatusKey(s: string): StockDocStatus {
  return (statuses as string[]).includes(s) ? (s as StockDocStatus) : 'draft'
}

const sources = ['stock_adjustment', 'stock_transfer', 'stock_count', 'sales_invoice', 'purchase_bill', 'opening_stock'] as const
export type StockSourceKey = (typeof sources)[number] | 'other'

/** A stock move's source_type → i18n suffix (inventory.source.<key>). */
export function stockSourceKey(s: string): StockSourceKey {
  return (sources as readonly string[]).includes(s) ? (s as StockSourceKey) : 'other'
}

/** Sums quantities per item across warehouses (4-place decimal strings, summed in ten-thousandths). */
export function qtyByItem(rows: Array<{ item_id: string; qty: string }>): Map<string, string> {
  const acc = new Map<string, bigint>()
  for (const r of rows) acc.set(r.item_id, (acc.get(r.item_id) ?? 0n) + toTenThousandths(r.qty))
  const out = new Map<string, string>()
  for (const [k, v] of acc) out.set(k, fromTenThousandths(v))
  return out
}

function toTenThousandths(v: string): bigint {
  const m = /^(-)?(\d+)(?:\.(\d+))?$/.exec(v.trim())
  if (!m) return 0n
  const n = BigInt(m[2] ?? '0') * 10000n + BigInt(((m[3] ?? '') + '0000').slice(0, 4))
  return m[1] ? -n : n
}

function fromTenThousandths(n: bigint): string {
  const neg = n < 0n
  const a = neg ? -n : n
  return `${neg ? '-' : ''}${a / 10000n}.${(a % 10000n).toString().padStart(4, '0')}`
}

/** A row of DJP's goods/service code reference (A = goods, B = service). */
export interface CoretaxCode {
  kind: 'A' | 'B'
  code: string
  description: string
}

/** Searches the Coretax goods/service code list (max 50 rows). Debounce q before passing it in. */
export const useCoretaxCodes = (businessId: string, kind: CoretaxKind, q: string) =>
  useQuery({
    queryKey: ['coretax-codes', kind, q] as const,
    queryFn: ({ signal }) => api.get<CoretaxCode[]>(biz(businessId, '/items/coretax-codes'), { kind, q: q || undefined }, signal),
    staleTime: 10 * 60_000,
    placeholderData: (prev) => prev,
  })
