import { useEffect, useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Button, Checkbox, Dialog, TextField } from '@notulen/ui'
import { api, biz, isApiError } from '../lib/api'
import { useSave } from '../lib/mutation'
import { formatRate, taxKeys, useTaxes, type TaxGroup } from '../lib/tax'

interface GroupInput {
  code: string
  name: string
  tax_ids: string[]
  is_archived: boolean
}

/** Create or edit a tax group: two or more taxes applied together, e.g. PPN 12% + PPh 23. */
export function TaxGroupDialog({ businessId, open, onClose, group, canDelete }: { businessId: string; open: boolean; onClose: () => void; group: TaxGroup | null; canDelete: boolean }) {
  const t = useT()
  const { locale } = useLocale()
  const taxes = useTaxes(businessId)
  const [f, setF] = useState<GroupInput>({ code: '', name: '', tax_ids: [], is_archived: false })
  useEffect(() => {
    if (open) setF(group ? { code: group.code, name: group.name, tax_ids: group.tax_ids, is_archived: group.is_archived } : { code: '', name: '', tax_ids: [], is_archived: false })
  }, [open, group])

  const create = useSave({
    mutationFn: (v: GroupInput, ctx) => api.post<TaxGroup>(biz(businessId, '/tax-groups'), v, ctx),
    invalidate: () => [taxKeys.groups(businessId)],
    success: 'tax.group.saved',
    quietCodes: ['code_taken'],
    onSuccess: onClose,
  })
  const update = useSave({
    mutationFn: (v: GroupInput) => api.put<TaxGroup>(biz(businessId, `/tax-groups/${group!.id}`), v),
    optimistic: { queryKey: () => taxKeys.groups(businessId), update: (old, v) => (old as TaxGroup[] | undefined)?.map((g) => (g.id === group?.id ? { ...g, ...v } : g)) },
    invalidate: () => [taxKeys.groups(businessId)],
    success: 'tax.group.saved',
    quietCodes: ['code_taken'],
    onSuccess: onClose,
  })
  const remove = useSave({
    mutationFn: () => api.delete(biz(businessId, `/tax-groups/${group!.id}`)),
    invalidate: () => [taxKeys.groups(businessId)],
    success: 'tax.group.deleted',
    onSuccess: onClose,
  })
  const save = group ? update : create
  const errs = save.fieldErrors
  const codeTaken = isApiError(save.error) && save.error.code === 'code_taken'
  // Archived taxes already in the group stay visible so they can be removed.
  const list = (taxes.data ?? []).filter((x) => !x.is_archived || f.tax_ids.includes(x.id))
  const toggle = (id: string, on: boolean) => setF((x) => ({ ...x, tax_ids: on ? [...x.tax_ids, id] : x.tax_ids.filter((y) => y !== id) }))

  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="md"
      title={group ? t('tax.group.edit') : t('tax.group.new')}
      footer={
        <>
          {group && canDelete && <Button variant="ghost" className="mr-auto !text-negative" label={t('common.delete')} loading={remove.isPending} onClick={() => remove.mutate()} />}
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
        <div className="grid grid-cols-[160px_1fr] gap-3">
          <TextField label={t('tax.code')} value={f.code} onChange={(e) => setF({ ...f, code: e.target.value })} error={errs.code ?? (codeTaken ? t('error.code_taken') : undefined)} autoFocus />
          <TextField label={t('tax.name')} value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} error={errs.name} />
        </div>
        <div className="flex flex-col gap-2">
          <p className="text-[13px] font-medium text-ink">{t('tax.group.taxes')}</p>
          <div className="flex max-h-72 flex-col gap-2.5 overflow-y-auto rounded-[8px] border border-border px-3.5 py-3">
            {list.map((x) => (
              <Checkbox
                key={x.id}
                checked={f.tax_ids.includes(x.id)}
                onChange={(on) => toggle(x.id, on)}
                label={`${x.code} · ${x.name}`}
                description={`${t(`tax.kind.${x.kind}`)} · ${formatRate(x.rate, locale)}${x.is_withholding ? ` · ${t('tax.withheld')}` : ''}`}
              />
            ))}
          </div>
          <p className={errs.tax_ids ? 'text-[12px] text-negative' : 'text-[12px] text-ink-dim'}>{errs.tax_ids ?? t('tax.group.taxes.help')}</p>
        </div>
        {group && <Checkbox checked={f.is_archived} onChange={(v) => setF({ ...f, is_archived: v })} label={t('tax.archive')} />}
        <button type="submit" className="hidden" />
      </form>
    </Dialog>
  )
}
