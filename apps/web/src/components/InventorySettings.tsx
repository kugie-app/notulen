import { useState } from 'react'
import { useT, type MessageKey } from '@notulen/i18n'
import { Badge, Button, Card, Checkbox, Dialog, EmptyState, PageSpinner, Switch, Table, TBody, TD, TextField, TH, THead, TR } from '@notulen/ui'
import { api, biz, isApiError } from '../lib/api'
import { errorMessage } from '../lib/errors'
import { can } from '../lib/grants'
import { invKeys, useInventorySettings, useItemCategories, useUnits, useWarehouses } from '../lib/inventory'
import { useSave } from '../lib/mutation'
import { useBusiness } from '../lib/queries'
import { Notice } from './AuthLayout'
import { ToggleRow } from './Settings'

/** The allow-negative-stock switch. Needs settings:edit. */
export function NegativeStockToggle({ businessId }: { businessId: string }) {
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const q = useInventorySettings(businessId)
  const save = useSave({
    mutationFn: (v: boolean) => api.put<{ allow_negative_stock: boolean }>(biz(businessId, '/inventory/settings'), { allow_negative_stock: v }),
    optimistic: { queryKey: () => invKeys.settings(businessId), update: (_old, v) => ({ allow_negative_stock: v }) },
    invalidate: () => [invKeys.settings(businessId)],
    success: 'inventory.settings.saved',
  })
  return (
    <ToggleRow
      title={t('inventory.settings.negative')}
      description={t('inventory.settings.negative.help')}
      control={<Switch checked={q.data?.allow_negative_stock ?? false} onChange={(v) => save.mutate(v)} disabled={q.isPending || !can(grants, 'settings', 'edit')} label={t('inventory.settings.negative')} />}
    />
  )
}

type Kind = 'units' | 'categories' | 'warehouses'

interface Row {
  id: string
  code?: string
  name: string
  address?: string
  is_archived: boolean
  is_default?: boolean
}

interface Draft {
  code: string
  name: string
  address: string
  is_archived: boolean
}

const path: Record<Kind, string> = { units: '/units', categories: '/item-categories', warehouses: '/warehouses' }
const titleKey: Record<Kind, MessageKey> = { units: 'inventory.units', categories: 'inventory.categories', warehouses: 'inventory.warehouses' }
const newKey: Record<Kind, MessageKey> = { units: 'inventory.units.new', categories: 'inventory.categories.new', warehouses: 'inventory.warehouses.new' }
const emptyKey: Record<Kind, MessageKey> = { units: 'inventory.units.empty', categories: 'inventory.categories.empty', warehouses: 'inventory.warehouses.empty' }
const helpKey: Record<Kind, MessageKey> = { units: 'inventory.units.help', categories: 'inventory.categories.help', warehouses: 'inventory.warehouses.help' }
const quiet = ['code_taken', 'unit_in_use', 'item_category_in_use', 'warehouse_in_use', 'warehouse_not_deletable', 'default_warehouse']

function useRows(businessId: string, kind: Kind) {
  const units = useUnits(businessId)
  const cats = useItemCategories(businessId)
  const whs = useWarehouses(businessId)
  const q = kind === 'units' ? units : kind === 'categories' ? cats : whs
  return { isPending: q.isPending, error: q.error, rows: (q.data ?? []) as Row[] }
}

/** Units, item categories or warehouses: a table with a create/edit dialog. */
export function MasterList({ businessId, kind }: { businessId: string; kind: Kind }) {
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const { isPending, error, rows } = useRows(businessId, kind)
  const [showArchived, setShowArchived] = useState(false)
  const [editing, setEditing] = useState<Row | 'new' | null>(null)
  const visible = rows.filter((r) => showArchived || !r.is_archived)
  const hasCode = kind !== 'categories'
  return (
    <Card
      title={t(titleKey[kind])}
      meta={
        <span className="flex items-center gap-4">
          <Checkbox checked={showArchived} onChange={setShowArchived} label={t('inventory.showArchived')} />
          {can(grants, 'inventory', 'create') && <Button size="sm" variant="secondary" label={t(newKey[kind])} onClick={() => setEditing('new')} />}
        </span>
      }
    >
      {isPending ? (
        <PageSpinner />
      ) : error ? (
        <EmptyState title={t('error.title')} description={t('error.loadFailed')} />
      ) : visible.length === 0 ? (
        <EmptyState title={t(emptyKey[kind])} description={t(helpKey[kind])} />
      ) : (
        <Table>
          <THead>
            <tr>
              {hasCode && <TH className="w-36">{t('inventory.code')}</TH>}
              <TH>{t('inventory.name')}</TH>
              {kind === 'warehouses' && <TH>{t('inventory.address')}</TH>}
              <TH className="w-32" />
            </tr>
          </THead>
          <TBody>
            {visible.map((r) => (
              <TR key={r.id} onClick={can(grants, 'inventory', 'edit') ? () => setEditing(r) : undefined}>
                {hasCode && <TD mono>{r.code}</TD>}
                <TD className="text-[13px]">{r.name}</TD>
                {kind === 'warehouses' && (
                  <TD muted className="text-[13px]">
                    <span className="block max-w-[320px] truncate">{r.address || '–'}</span>
                  </TD>
                )}
                <TD align="right">
                  {r.is_default && <Badge tone="ink">{t('inventory.warehouses.default')}</Badge>}
                  {r.is_archived && <Badge tone="faint">{t('inventory.archived')}</Badge>}
                </TD>
              </TR>
            ))}
          </TBody>
        </Table>
      )}
      {editing && <MasterDialog businessId={businessId} kind={kind} row={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </Card>
  )
}

function MasterDialog({ businessId, kind, row, onClose }: { businessId: string; kind: Kind; row: Row | null; onClose: () => void }) {
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const [d, setD] = useState<Draft>({ code: row?.code ?? '', name: row?.name ?? '', address: row?.address ?? '', is_archived: row?.is_archived ?? false })
  const body = () => {
    if (kind === 'categories') return row ? { name: d.name, is_archived: d.is_archived } : { name: d.name }
    if (kind === 'units') return row ? { code: d.code, name: d.name, is_archived: d.is_archived } : { code: d.code, name: d.name }
    return row ? { code: d.code, name: d.name, address: d.address, is_archived: d.is_archived } : { code: d.code, name: d.name, address: d.address }
  }
  const save = useSave({
    mutationFn: (_: void, ctx) => (row ? api.put(biz(businessId, `${path[kind]}/${row.id}`), body()) : api.post(biz(businessId, path[kind]), body(), ctx)),
    invalidate: () => [invKeys.all(businessId)],
    success: 'inventory.settings.saved',
    quietCodes: quiet,
    onSuccess: onClose,
  })
  const remove = useSave({
    mutationFn: () => api.delete(biz(businessId, `${path[kind]}/${row!.id}`)),
    invalidate: () => [invKeys.all(businessId)],
    success: 'inventory.settings.deleted',
    quietCodes: quiet,
    onSuccess: onClose,
  })
  const failure = [save.error, remove.error].find((e) => isApiError(e) && quiet.includes(e.code))
  const inUse = isApiError(remove.error) && remove.error.status === 409 && remove.error.code !== 'warehouse_not_deletable'
  return (
    <Dialog
      open
      onClose={onClose}
      size="sm"
      title={row ? row.name : t(newKey[kind])}
      footer={
        <>
          {row && can(grants, 'inventory', 'delete') && !row.is_default && (
            <Button variant="ghost" className="mr-auto !text-negative" label={t('common.delete')} loading={remove.isPending} onClick={() => remove.mutate()} />
          )}
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} onClick={() => save.mutate()} />
        </>
      }
    >
      <form
        className="flex flex-col gap-3.5"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        {kind !== 'categories' && (
          <TextField label={t('inventory.code')} value={d.code} onChange={(e) => setD({ ...d, code: e.target.value })} error={save.fieldErrors.code} autoFocus required />
        )}
        <TextField
          label={t('inventory.name')}
          value={d.name}
          onChange={(e) => setD({ ...d, name: e.target.value })}
          helper={kind === 'units' ? t('inventory.units.nameHelp') : undefined}
          error={save.fieldErrors.name}
          autoFocus={kind === 'categories'}
        />
        {kind === 'warehouses' && <TextField label={t('inventory.address')} value={d.address} onChange={(e) => setD({ ...d, address: e.target.value })} />}
        {row && !row.is_default && <Checkbox checked={d.is_archived} onChange={(v) => setD({ ...d, is_archived: v })} label={t('inventory.archive')} description={t('inventory.archive.help')} />}
        {failure ? (
          <Notice tone="error">
            {isApiError(failure) && failure.code === 'code_taken' ? t('inventory.codeTaken') : errorMessage(failure, t)}
            {inUse && !d.is_archived ? ` ${t('inventory.archiveInstead')}` : ''}
          </Notice>
        ) : null}
        <button type="submit" hidden />
      </form>
    </Dialog>
  )
}
