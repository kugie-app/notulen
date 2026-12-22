import { Link, useNavigate } from '@tanstack/react-router'
import { useEffect, useMemo, useState } from 'react'
import { formatDate, useLocale, useT, type MessageKey } from '@notulen/i18n'
import {
  Amount,
  Button,
  buttonClasses,
  Card,
  Checkbox,
  Combobox,
  DateInput,
  Dialog,
  EmptyState,
  PageContent,
  PageHeading,
  PageSpinner,
  SearchField,
  Select,
  Table,
  TBody,
  TD,
  TextField,
  TH,
  THead,
  toCents,
  TopBar,
  TR,
} from '@notulen/ui'
import { api, biz, isApiError } from '../lib/api'
import { today } from '../lib/dates'
import { errorMessage } from '../lib/errors'
import { can } from '../lib/grants'
import {
  invKeys,
  pageRange,
  STOCK_DOC_PAGE,
  useCountBook,
  useItemOptions,
  useStockDoc,
  useStockDocs,
  useStockOnHand,
  useUnits,
  useWarehouseOptions,
  type Adjustment,
  type StockCount,
  type StockDocKind,
  type StockDocStatus,
  type Transfer,
} from '../lib/inventory'
import { useAccountOptions } from '../lib/ledger'
import { useSave } from '../lib/mutation'
import { useUnsaved } from '../lib/unsaved'
import { formatQty } from '../lib/qty'
import { useBusiness } from '../lib/queries'
import { Notice } from './AuthLayout'
import { DocStatusBadge, InventoryCrumb } from './InventoryTabs'
import { newStockLine, StockLinesEditor, usedLines, type LineMode, type StockEditorLine } from './InventoryLines'
import { SaveButton } from './SaveButton'

const modeOf: Record<StockDocKind, LineMode> = { 'stock-adjustments': 'adjustment', 'stock-transfers': 'transfer', 'stock-counts': 'count' }
const newLabel: Record<StockDocKind, MessageKey> = {
  'stock-adjustments': 'inventory.adjustments.new',
  'stock-transfers': 'inventory.transfers.new',
  'stock-counts': 'inventory.counts.new',
}
const emptyLabel: Record<StockDocKind, MessageKey> = {
  'stock-adjustments': 'inventory.adjustments.empty',
  'stock-transfers': 'inventory.transfers.empty',
  'stock-counts': 'inventory.counts.empty',
}

/** Typed navigation to a document's own page. */
export function useOpenDoc(businessId: string) {
  const navigate = useNavigate()
  return (kind: StockDocKind, docId: string) => {
    if (kind === 'stock-adjustments') return navigate({ to: '/b/$businessId/inventory/adjustments/$docId', params: { businessId, docId } })
    if (kind === 'stock-transfers') return navigate({ to: '/b/$businessId/inventory/transfers/$docId', params: { businessId, docId } })
    return navigate({ to: '/b/$businessId/inventory/counts/$docId', params: { businessId, docId } })
  }
}

/** "New ..." link button for a document kind. */
export function NewDocButton({ businessId, kind }: { businessId: string; kind: StockDocKind }) {
  const t = useT()
  const cls = buttonClasses({ size: 'sm' })
  if (kind === 'stock-adjustments')
    return (
      <Link to="/b/$businessId/inventory/adjustments/new" params={{ businessId }} className={cls}>
        {t(newLabel[kind])}
      </Link>
    )
  if (kind === 'stock-transfers')
    return (
      <Link to="/b/$businessId/inventory/transfers/new" params={{ businessId }} className={cls}>
        {t(newLabel[kind])}
      </Link>
    )
  return (
    <Link to="/b/$businessId/inventory/counts/new" params={{ businessId }} className={cls}>
      {t(newLabel[kind])}
    </Link>
  )
}

const statusOptions: Record<StockDocKind, StockDocStatus[]> = {
  'stock-adjustments': ['posted', 'void'],
  'stock-transfers': ['in_transit', 'received', 'void'],
  'stock-counts': ['draft', 'posted', 'void'],
}

/** List of adjustments, transfers or counts in a date range, with search, status filter and paging. */
export function StockDocList({ businessId, kind, from, to }: { businessId: string; kind: StockDocKind; from: string; to: string }) {
  const t = useT()
  const { locale } = useLocale()
  const open = useOpenDoc(businessId)
  const [search, setSearch] = useState('')
  const [status, setStatus] = useState<StockDocStatus | ''>('')
  const [page, setPage] = useState(0)
  const q = useStockDocs(businessId, kind, { from, to, q: search, status, page })
  // A new filter starts on the first page.
  useEffect(() => setPage(0), [from, to, search, status])
  const rows = q.data?.rows ?? []
  const total = q.data?.total ?? 0
  const range = pageRange(page, STOCK_DOC_PAGE, total)
  const filtered = search.trim() !== '' || status !== ''
  const transfer = kind === 'stock-transfers'
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-3">
        <SearchField className="w-72 max-w-full" size="sm" shortcut="" placeholder={t('inventory.docs.search')} aria-label={t('inventory.docs.search')} value={search} onChange={(e) => setSearch(e.target.value)} />
        <Select<StockDocStatus | ''>
          className="w-48"
          value={status}
          onChange={setStatus}
          options={[{ value: '', label: t('inventory.docs.allStatuses') }, ...statusOptions[kind].map((s) => ({ value: s, label: t(`inventory.status.${s}`) }))]}
        />
      </div>
      <div className="overflow-hidden rounded-[10px] border border-border">
        {q.isPending ? (
          <PageSpinner />
        ) : q.error ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : rows.length === 0 ? (
          <EmptyState title={filtered ? t('inventory.docs.emptyFiltered') : t(emptyLabel[kind])} description={filtered ? undefined : t('inventory.docs.emptyBody')} />
        ) : (
          <div className="overflow-x-auto">
            <Table className="min-w-[860px]">
              <THead>
                <tr>
                  <TH className="w-28">{t('ledger.date')}</TH>
                  <TH className="w-44">{t('ledger.number')}</TH>
                  <TH className="w-56">{transfer ? t('inventory.docs.route') : t('inventory.warehouse')}</TH>
                  <TH>{t('inventory.memo')}</TH>
                  <TH align="right" className="w-16">
                    {t('inventory.docs.lines')}
                  </TH>
                  <TH align="right" className="w-36">
                    {t('inventory.line.value')}
                  </TH>
                  <TH className="w-36">{t('inventory.status')}</TH>
                </tr>
              </THead>
              <TBody>
                {rows.map((d) => (
                  <TR key={d.id} onClick={() => void open(kind, d.id)} className={d.status === 'void' ? 'opacity-60' : undefined}>
                    <TD muted className="text-[13px]">
                      {formatDate(d.date, locale)}
                    </TD>
                    <TD mono>{d.number}</TD>
                    <TD className="text-[13px]">
                      <span className="block max-w-[220px] truncate">{transfer ? `${d.warehouse_name} → ${d.to_warehouse_name ?? ''}` : d.warehouse_name}</span>
                    </TD>
                    <TD muted className="text-[13px]">
                      <span className="block max-w-[320px] truncate">{d.memo || '–'}</span>
                    </TD>
                    <TD align="right" mono muted>
                      {d.line_count}
                    </TD>
                    <TD align="right" mono className={d.total.startsWith('-') ? 'text-negative' : undefined}>
                      <Amount value={d.total} symbol={false} />
                    </TD>
                    <TD>
                      <DocStatusBadge status={d.status} />
                    </TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          </div>
        )}
      </div>
      {total > STOCK_DOC_PAGE && (
        <div className="flex items-center justify-end gap-3 text-[13px] text-ink-dim">
          <span>{t('inventory.docs.pageRange', { first: range.first, last: range.last, total })}</span>
          <Button size="sm" variant="secondary" label={t('inventory.docs.prev')} disabled={page === 0 || q.isFetching} onClick={() => setPage((p) => Math.max(0, p - 1))} />
          <Button size="sm" variant="secondary" label={t('inventory.docs.next')} disabled={page + 1 >= range.pages || q.isFetching} onClick={() => setPage((p) => p + 1)} />
        </div>
      )}
    </div>
  )
}

type AnyDoc = Adjustment | Transfer | StockCount

interface Header {
  date: string
  warehouse_id: string | null
  to_warehouse_id: string | null
  account_id: string | null
  reason: string
  memo: string
  receive_now: boolean
  received_date: string
}

function headerOf(kind: StockDocKind, doc: AnyDoc | null, defaultWh: string | null): Header {
  const h: Header = { date: today(), warehouse_id: defaultWh, to_warehouse_id: null, account_id: null, reason: '', memo: '', receive_now: true, received_date: '' }
  if (!doc) return h
  h.date = doc.date.slice(0, 10)
  h.memo = doc.memo
  if (kind === 'stock-transfers') {
    const tr = doc as Transfer
    h.warehouse_id = tr.from_warehouse_id
    h.to_warehouse_id = tr.to_warehouse_id
    h.received_date = tr.received_date?.slice(0, 10) ?? ''
    // Editing an in-transit transfer re-sends it; receiving stays a separate step.
    h.receive_now = false
  } else {
    const d = doc as Adjustment | StockCount
    h.warehouse_id = d.warehouse_id
    h.account_id = d.account_id
    if (kind === 'stock-adjustments') h.reason = (doc as Adjustment).reason
  }
  return h
}

function linesOf(kind: StockDocKind, doc: AnyDoc | null): StockEditorLine[] {
  if (!doc || !doc.lines?.length) return [newStockLine()]
  if (kind === 'stock-counts')
    return (doc as StockCount).lines.map((l) => ({ ...newStockLine(), item_id: l.item_id, qty: l.counted_qty, description: l.description }))
  if (kind === 'stock-transfers') return (doc as Transfer).lines.map((l) => ({ ...newStockLine(), item_id: l.item_id, qty: l.qty, description: l.description }))
  return (doc as Adjustment).lines.map((l) => {
    const neg = l.qty.startsWith('-')
    return { ...newStockLine(), item_id: l.item_id, qty: neg ? l.qty.slice(1) : l.qty, sign: neg ? -1 : 1, unit_cost: neg || toCents(l.unit_cost) === 0n ? '' : l.unit_cost, description: l.description }
  })
}

function bodyOf(kind: StockDocKind, h: Header, lines: StockEditorLine[]) {
  const used = usedLines(lines, modeOf[kind])
  if (kind === 'stock-adjustments')
    return {
      date: h.date,
      warehouse_id: h.warehouse_id,
      reason: h.reason,
      account_id: h.account_id,
      memo: h.memo,
      lines: used.map((l) => ({ item_id: l.item_id, qty: l.sign === -1 ? `-${l.qty}` : l.qty, unit_cost: l.sign === 1 && l.unit_cost ? l.unit_cost : '0', description: l.description })),
    }
  if (kind === 'stock-transfers')
    return {
      date: h.date,
      from_warehouse_id: h.warehouse_id,
      to_warehouse_id: h.to_warehouse_id,
      received_date: h.receive_now && h.received_date ? h.received_date : null,
      receive_now: h.receive_now,
      memo: h.memo,
      lines: used.map((l) => ({ item_id: l.item_id, qty: l.qty, description: l.description })),
    }
  return {
    date: h.date,
    warehouse_id: h.warehouse_id,
    account_id: h.account_id,
    memo: h.memo,
    lines: used.map((l) => ({ item_id: l.item_id, counted_qty: l.qty, description: l.description })),
  }
}

/**
 * Create or edit a stock document. Adjustments can be edited after posting
 * (the server reposts); counts only while draft; transfers while in transit.
 */
export function StockDocForm({ businessId, kind, doc, onDone }: { businessId: string; kind: StockDocKind; doc: AnyDoc | null; onDone?: (id: string) => void }) {
  const t = useT()
  const open = useOpenDoc(businessId)
  const business = useBusiness(businessId).data
  const lockDate = business?.lock_date?.slice(0, 10)
  const mode = modeOf[kind]
  const wh = useWarehouseOptions(businessId)
  const items = useItemOptions(businessId, true)
  const units = useUnits(businessId).data ?? []
  const { options: accounts } = useAccountOptions(businessId)
  const [h, setH] = useState<Header>(() => headerOf(kind, doc, wh.defaultId))
  const [lines, setLines] = useState<StockEditorLine[]>(() => linesOf(kind, doc))
  const unsaved = useUnsaved([h, lines])
  // The default warehouse arrives after the first render on a cold cache.
  useEffect(() => {
    if (!doc && !h.warehouse_id && wh.defaultId) setH((x) => ({ ...x, warehouse_id: wh.defaultId }))
  }, [doc, h.warehouse_id, wh.defaultId])
  const set = <K extends keyof Header>(k: K, v: Header[K]) => setH((x) => ({ ...x, [k]: v }))
  const locked = Boolean(lockDate && h.date <= lockDate)
  const used = usedLines(lines, mode)

  const save = useSave({
    mutationFn: (_: void, ctx) =>
      doc ? api.put<AnyDoc>(biz(businessId, `/${kind}/${doc.id}`), bodyOf(kind, h, lines)) : api.post<AnyDoc>(biz(businessId, `/${kind}`), bodyOf(kind, h, lines), ctx),
    invalidate: () => [invKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: kind === 'stock-counts' ? 'inventory.counts.saved' : 'inventory.doc.saved',
    quietCodes: ['period_locked', 'insufficient_stock', 'stock_already_used', 'not_in_transit'],
    onSuccess: (r) => {
      unsaved.markSaved()
      if (onDone) onDone(r.id)
      else void open(kind, r.id)
    },
  })
  const serverError = isApiError(save.error) && (['period_locked', 'insufficient_stock', 'stock_already_used', 'not_in_transit'].includes(save.error.code) || save.error.isInvalid) ? errorMessage(save.error, t) : null

  // Counts: book quantities at the count date. A saved draft asks the server for its
  // warehouse on that date (ignoring the count itself); a new count uses stock on hand now.
  const savedCount = kind === 'stock-counts' && doc !== null && h.warehouse_id === (doc as StockCount).warehouse_id
  const countBook = useCountBook(businessId, doc?.id ?? '', h.date, savedCount)
  const onHand = useStockOnHand(businessId, { warehouse_id: h.warehouse_id ?? undefined })
  const bookRows = useMemo(
    () =>
      savedCount
        ? (countBook.data?.rows ?? []).map((r) => ({ item_id: r.item_id, qty: r.book_qty }))
        : (onHand.data?.rows ?? []).map((r) => ({ item_id: r.item_id, qty: r.qty })),
    [savedCount, countBook.data, onHand.data],
  )
  const bookQty = useMemo(() => (kind === 'stock-counts' && h.warehouse_id ? new Map(bookRows.map((r) => [r.item_id, r.qty])) : undefined), [kind, h.warehouse_id, bookRows])
  const bookPending = savedCount ? countBook.isPending : onHand.isPending
  const fillFromBook = () => {
    const rows = bookRows.filter((r) => items.byId.has(r.item_id) && Number(r.qty) !== 0)
    if (rows.length) setLines(rows.map((r) => ({ ...newStockLine(), item_id: r.item_id, qty: r.qty })))
  }

  return (
    <form
      className="flex flex-col gap-6"
      onSubmit={(e) => {
        e.preventDefault()
        if (!locked && used.length > 0) save.mutate()
      }}
    >
      {unsaved.dialog}
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
        <DateInput label={t('ledger.date')} value={h.date} onChange={(v) => set('date', v)} error={locked ? t('error.period_locked') : save.fieldErrors.date} required />
        <Select
          label={kind === 'stock-transfers' ? t('inventory.transfer.from') : t('inventory.warehouse')}
          value={h.warehouse_id}
          onChange={(v) => set('warehouse_id', v)}
          options={wh.options}
          placeholder={t('inventory.pickWarehouse')}
          error={save.fieldErrors.warehouse_id ?? save.fieldErrors.from_warehouse_id}
        />
        {kind === 'stock-transfers' ? (
          <Select
            label={t('inventory.transfer.to')}
            value={h.to_warehouse_id}
            onChange={(v) => set('to_warehouse_id', v)}
            options={wh.options.filter((o) => o.value !== h.warehouse_id)}
            placeholder={t('inventory.pickWarehouse')}
            error={save.fieldErrors.to_warehouse_id}
          />
        ) : (
          <Combobox
            label={t('inventory.offsetAccount')}
            value={h.account_id}
            onChange={(v) => set('account_id', v)}
            options={accounts}
            placeholder={t('inventory.offsetAccount.default')}
            helper={t('inventory.offsetAccount.help')}
            error={save.fieldErrors.account_id}
          />
        )}
      </div>
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
        {kind === 'stock-adjustments' && <TextField label={t('inventory.reason')} value={h.reason} onChange={(e) => set('reason', e.target.value)} placeholder={t('inventory.reason.placeholder')} />}
        <TextField fieldClassName={kind === 'stock-adjustments' ? 'lg:col-span-2' : 'lg:col-span-3'} label={t('inventory.memo')} value={h.memo} onChange={(e) => set('memo', e.target.value)} />
      </div>
      {kind === 'stock-transfers' && !doc && (
        <div className="flex flex-wrap items-end gap-4">
          <Checkbox checked={h.receive_now} onChange={(v) => set('receive_now', v)} label={t('inventory.transfer.receiveNow')} description={t('inventory.transfer.receiveNow.help')} />
          {h.receive_now && <DateInput className="w-48" label={t('inventory.transfer.receivedDate')} value={h.received_date || h.date} min={h.date} onChange={(v) => set('received_date', v)} error={save.fieldErrors.received_date} />}
        </div>
      )}
      <Card
        title={t('inventory.lines')}
        meta={
          kind === 'stock-counts' && h.warehouse_id ? (
            <button type="button" className="font-medium text-ink hover:underline" onClick={fillFromBook} disabled={bookPending}>
              {t('inventory.counts.fillFromBook')}
            </button>
          ) : undefined
        }
        className="pb-4"
      >
        <div className="overflow-x-auto">
          <div className="min-w-[760px]">
            <StockLinesEditor businessId={businessId} mode={mode} lines={lines} onChange={setLines} itemsById={items.byId} units={units} errors={save.fieldErrors} bookQty={bookQty} />
          </div>
        </div>
      </Card>
      {serverError && <Notice tone="error">{serverError}</Notice>}
      <div className="flex justify-end gap-2">
        <SaveButton type="submit" label={kind === 'stock-counts' ? t('inventory.counts.saveDraft') : doc ? t('common.save') : t('inventory.doc.post')} loading={save.isPending} disabled={locked || used.length === 0} />
      </div>
    </form>
  )
}

/** Read-only lines of a document (void documents, transfers, posted counts). */
export function StockDocLines({ businessId, kind, doc }: { businessId: string; kind: StockDocKind; doc: AnyDoc }) {
  const t = useT()
  const { locale } = useLocale()
  const items = useItemOptions(businessId)
  const name = (id: string) => {
    const it = items.byId.get(id)
    return it ? `${it.code} · ${it.name}` : '…'
  }
  return (
    <Table>
      <THead>
        <tr>
          <TH>{t('inventory.line.item')}</TH>
          {kind === 'stock-counts' ? (
            <>
              <TH align="right">{t('inventory.line.book')}</TH>
              <TH align="right">{t('inventory.line.counted')}</TH>
              <TH align="right">{t('inventory.line.diff')}</TH>
            </>
          ) : (
            <TH align="right">{t('inventory.line.qty')}</TH>
          )}
          <TH align="right">{t('inventory.line.value')}</TH>
          <TH>{t('inventory.line.description')}</TH>
        </tr>
      </THead>
      <TBody>
        {kind === 'stock-counts'
          ? (doc as StockCount).lines.map((l, i) => (
              <TR key={l.id ?? i}>
                <TD className="text-[13px]">{name(l.item_id)}</TD>
                <TD align="right" mono>
                  {formatQty(l.book_qty, locale)}
                </TD>
                <TD align="right" mono>
                  {formatQty(l.counted_qty, locale)}
                </TD>
                <TD align="right" mono className={l.diff_qty && Number(l.diff_qty) < 0 ? 'text-negative' : undefined}>
                  {formatQty(l.diff_qty, locale)}
                </TD>
                <TD align="right" mono>
                  <Amount value={l.total_cost} symbol={false} />
                </TD>
                <TD muted className="text-[13px]">
                  {l.description}
                </TD>
              </TR>
            ))
          : (doc as Adjustment | Transfer).lines.map((l, i) => (
              <TR key={l.id ?? i}>
                <TD className="text-[13px]">{name(l.item_id)}</TD>
                <TD align="right" mono className={l.qty.startsWith('-') ? 'text-negative' : undefined}>
                  {formatQty(l.qty, locale)}
                </TD>
                <TD align="right" mono>
                  <Amount value={l.total_cost} symbol={false} />
                </TD>
                <TD muted className="text-[13px]">
                  {l.description}
                </TD>
              </TR>
            ))}
      </TBody>
    </Table>
  )
}

/** Confirm and void a document (stock moves and journal are reversed). */
export function VoidDocButton({ businessId, kind, docId }: { businessId: string; kind: StockDocKind; docId: string }) {
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const [open, setOpen] = useState(false)
  const voidDoc = useSave({
    mutationFn: () => api.post(biz(businessId, `/${kind}/${docId}/void`)),
    invalidate: () => [invKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'inventory.doc.voided',
    onSuccess: () => setOpen(false),
  })
  if (!can(grants, 'inventory', 'delete')) return null
  return (
    <>
      <Button variant="ghost" size="sm" className="!text-negative" label={t('inventory.doc.void')} onClick={() => setOpen(true)} />
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        size="sm"
        title={t('inventory.doc.void.title')}
        description={t('inventory.doc.void.body')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setOpen(false)} />
            <Button variant="danger" label={t('inventory.doc.void')} loading={voidDoc.isPending} onClick={() => voidDoc.mutate()} />
          </>
        }
      />
    </>
  )
}

/** Receive an in-transit transfer on a chosen date. */
export function ReceiveTransferButton({ businessId, transfer }: { businessId: string; transfer: Transfer }) {
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const [open, setOpen] = useState(false)
  const [date, setDate] = useState(today())
  const receive = useSave({
    mutationFn: (d: string) => api.post<Transfer>(biz(businessId, `/stock-transfers/${transfer.id}/receive`), { date: d }),
    invalidate: () => [invKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'inventory.transfers.received',
    onSuccess: () => setOpen(false),
  })
  if (!can(grants, 'inventory', 'edit')) return null
  return (
    <>
      <Button size="sm" label={t('inventory.transfers.receive')} onClick={() => setOpen(true)} />
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        size="sm"
        title={t('inventory.transfers.receive.title')}
        description={t('inventory.transfers.receive.body')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setOpen(false)} />
            <Button label={t('inventory.transfers.receive')} loading={receive.isPending} onClick={() => receive.mutate(date)} />
          </>
        }
      >
        <DateInput label={t('inventory.transfer.receivedDate')} value={date} min={transfer.date.slice(0, 10)} onChange={setDate} error={receive.fieldErrors.date ?? receive.fieldErrors.received_date} />
      </Dialog>
    </>
  )
}

/** Header facts for a document's page: warehouse(s), date, account. */
export function DocFacts({ businessId, kind, doc }: { businessId: string; kind: StockDocKind; doc: AnyDoc }) {
  const t = useT()
  const { locale } = useLocale()
  const wh = useWarehouseOptions(businessId)
  const whName = (id: string | null | undefined) => (id ? (wh.byId.get(id)?.name ?? '…') : '–')
  const f: Array<[string, string]> = [[t('ledger.date'), formatDate(doc.date, locale, 'long')]]
  {
    if (kind === 'stock-transfers') {
      const tr = doc as Transfer
      f.push([t('inventory.transfer.from'), whName(tr.from_warehouse_id)], [t('inventory.transfer.to'), whName(tr.to_warehouse_id)])
      f.push([t('inventory.transfer.receivedDate'), tr.received_date ? formatDate(tr.received_date, locale, 'long') : '–'])
    } else {
      f.push([t('inventory.warehouse'), whName((doc as Adjustment | StockCount).warehouse_id)])
      if (kind === 'stock-adjustments' && (doc as Adjustment).reason) f.push([t('inventory.reason'), (doc as Adjustment).reason])
    }
    if (doc.memo) f.push([t('inventory.memo'), doc.memo])
  }
  const facts = f
  return (
    <dl className="flex flex-wrap gap-x-10 gap-y-3">
      {facts.map(([k, v]) => (
        <div key={k} className="flex flex-col gap-0.5">
          <dt className="text-[12px] text-ink-faint">{k}</dt>
          <dd className="text-[14px] text-ink">{v}</dd>
        </div>
      ))}
    </dl>
  )
}


const listRoute = {
  'stock-adjustments': '/b/$businessId/inventory/adjustments',
  'stock-transfers': '/b/$businessId/inventory/transfers',
  'stock-counts': '/b/$businessId/inventory/counts',
} as const
const listLabel: Record<StockDocKind, MessageKey> = {
  'stock-adjustments': 'inventory.tab.adjustments',
  'stock-transfers': 'inventory.tab.transfers',
  'stock-counts': 'inventory.tab.counts',
}

/** Post a draft stock count: fills book quantities and posts the difference. */
function PostCountButton({ businessId, count }: { businessId: string; count: StockCount }) {
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const [open, setOpen] = useState(false)
  const post = useSave({
    mutationFn: () => api.post<StockCount>(biz(businessId, `/stock-counts/${count.id}/post`)),
    invalidate: () => [invKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'inventory.counts.posted',
    quietCodes: ['period_locked', 'insufficient_stock'],
    onSuccess: () => setOpen(false),
  })
  if (!can(grants, 'inventory', 'edit')) return null
  return (
    <>
      <Button size="sm" label={t('inventory.counts.post')} onClick={() => setOpen(true)} />
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        size="sm"
        title={t('inventory.counts.post.title')}
        description={t('inventory.counts.post.body')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setOpen(false)} />
            <Button label={t('inventory.counts.post')} loading={post.isPending} onClick={() => post.mutate()} />
          </>
        }
      >
        {post.error ? <Notice tone="error">{errorMessage(post.error, t)}</Notice> : null}
      </Dialog>
    </>
  )
}

/** A stock document's own page: facts, lines (editable while allowed) and actions. */
export function StockDocPage({ businessId, kind, docId }: { businessId: string; kind: StockDocKind; docId: string }) {
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const q = useStockDoc<AnyDoc>(businessId, kind, docId)
  const doc = q.data
  const status = doc?.status ?? ''
  const editable =
    can(grants, 'inventory', 'edit') &&
    ((kind === 'stock-adjustments' && status === 'posted') || (kind === 'stock-counts' && status === 'draft') || (kind === 'stock-transfers' && status === 'in_transit'))

  return (
    <>
      <TopBar
        title={
          <InventoryCrumb
            businessId={businessId}
            items={[
              <Link key="l" to={listRoute[kind]} params={{ businessId }} className="hover:text-ink">
                {t(listLabel[kind])}
              </Link>,
              doc?.number ?? '…',
            ]}
          />
        }
        actions={
          doc && (
            <>
              {status !== 'void' && <VoidDocButton businessId={businessId} kind={kind} docId={doc.id} />}
              {kind === 'stock-transfers' && status === 'in_transit' && <ReceiveTransferButton businessId={businessId} transfer={doc as Transfer} />}
              {kind === 'stock-counts' && status === 'draft' && <PostCountButton businessId={businessId} count={doc as StockCount} />}
            </>
          )
        }
      />
      <PageContent>
        {q.isPending ? (
          <PageSpinner />
        ) : q.error || !doc ? (
          <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
        ) : (
          <>
            <PageHeading
              title={
                <span className="flex items-center gap-3">
                  <span className="font-mono">{doc.number}</span>
                  <DocStatusBadge status={doc.status} />
                </span>
              }
              subtitle={
                kind === 'stock-counts' && status === 'draft'
                  ? t('inventory.counts.draftHelp')
                  : kind === 'stock-transfers' && editable
                    ? t('inventory.transfers.editHelp')
                    : undefined
              }
            />
            {editable ? (
              <StockDocForm key={`${doc.id}:${doc.status}`} businessId={businessId} kind={kind} doc={doc} onDone={() => undefined} />
            ) : (
              <>
                <DocFacts businessId={businessId} kind={kind} doc={doc} />
                <Card className="overflow-hidden">
                  <StockDocLines businessId={businessId} kind={kind} doc={doc} />
                </Card>
              </>
            )}
          </>
        )}
      </PageContent>
    </>
  )
}
