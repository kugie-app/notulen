import { useEffect, useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, Combobox, DateInput, Dialog, MoneyInput, SegmentedControl } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { assetKeys, type Asset, type DisposalInput } from '../lib/assets'
import { useContactOptions } from '../lib/contacts'
import { dateOnly, today } from '../lib/dates'
import { useAccountOptions } from '../lib/ledger'
import { useSave } from '../lib/mutation'
import type { AccountRow } from '../lib/types'

const isProceedsAccount = (a: AccountRow) => a.category === 'cash_bank' || a.category === 'receivable'

/** Sell or write off an asset. */
export function AssetDisposeDialog({ businessId, asset, open, onClose }: { businessId: string; asset: Asset; open: boolean; onClose: () => void }) {
  const t = useT()
  const blank = (): DisposalInput => ({ date: today(), type: 'sale', proceeds: '', account_id: null, contact_id: null })
  const [f, setF] = useState<DisposalInput>(blank)
  useEffect(() => {
    if (open) setF(blank())
  }, [open])
  const set = <K extends keyof DisposalInput>(k: K, v: DisposalInput[K]) => setF((x) => ({ ...x, [k]: v }))
  const accounts = useAccountOptions(businessId, isProceedsAccount)
  const contacts = useContactOptions(businessId, 'all', open)

  const dispose = useSave({
    mutationFn: (v: DisposalInput, ctx) => api.post<Asset>(biz(businessId, `/assets/${asset.id}/dispose`), v, ctx),
    invalidate: () => [assetKeys.all(businessId), ['biz', businessId, 'ledger']],
    success: 'assets.dispose.done',
    onSuccess: onClose,
  })
  const errs = dispose.fieldErrors
  const sale = f.type === 'sale'
  const submit = () =>
    dispose.mutate(sale ? { ...f, proceeds: f.proceeds || '0' } : { ...f, proceeds: '0', account_id: null, contact_id: null })

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t('assets.dispose.title')}
      description={t('assets.dispose.body')}
      footer={
        <>
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button variant="danger" label={t('assets.action.dispose')} loading={dispose.isPending} onClick={submit} />
        </>
      }
    >
      <SegmentedControl<DisposalInput['type']>
        value={f.type}
        onChange={(v) => set('type', v)}
        options={(['sale', 'write_off'] as const).map((v) => ({ value: v, label: t(`assets.dispose.type.${v}`) }))}
      />
      <DateInput label={t('assets.dispose.date')} value={f.date} onChange={(v) => set('date', v)} min={dateOnly(asset.acquisition_date) || undefined} error={errs.date} />
      {sale && (
        <>
          <MoneyInput label={t('assets.dispose.proceeds')} value={f.proceeds} onChange={(v) => set('proceeds', v)} error={errs.proceeds} />
          <Combobox
            label={t('assets.dispose.account')}
            helper={t('assets.dispose.account.help')}
            value={f.account_id}
            onChange={(v) => set('account_id', v)}
            options={accounts.options}
            error={errs.account_id}
          />
          <Combobox label={t('assets.dispose.buyer')} value={f.contact_id} onChange={(v) => set('contact_id', v)} options={contacts.options} error={errs.contact_id} />
        </>
      )}
    </Dialog>
  )
}
