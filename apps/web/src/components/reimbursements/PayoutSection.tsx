import { useEffect, useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, TextField } from '@notulen/ui'
import { api, biz } from '../../lib/api'
import { useSave } from '../../lib/mutation'
import { rmbKeys, useReimbursementOptions, type Payout } from '../../lib/reimbursements'
import { SettingsSection } from '../Settings'

/** Where this member's reimbursements are transferred to. */
export function PayoutSection({ businessId }: { businessId: string }) {
  const t = useT()
  const saved = useReimbursementOptions(businessId).data?.payout
  const [form, setForm] = useState<Payout>({ bank: '', account: '', account_name: '' })
  useEffect(() => {
    if (saved) setForm(saved)
  }, [saved])
  const save = useSave({
    mutationFn: (v: Payout) => api.put<Payout>(biz(businessId, '/reimbursements/payout'), v),
    invalidate: () => [rmbKeys.all(businessId)],
    success: 'payout.saved',
  })
  const same = saved && saved.bank === form.bank && saved.account === form.account && saved.account_name === form.account_name
  return (
    <SettingsSection title={t('payout.title')} description={t('payout.help')}>
      <div className="flex max-w-[480px] flex-col gap-4">
        <div className="flex flex-col gap-4 sm:flex-row sm:gap-3">
          <TextField fieldClassName="sm:w-40" label={t('payout.bank')} placeholder="BCA" value={form.bank} onChange={(e) => setForm({ ...form, bank: e.target.value })} error={save.fieldErrors.bank} />
          <TextField fieldClassName="flex-1" className="font-mono" inputMode="numeric" label={t('payout.account')} value={form.account} onChange={(e) => setForm({ ...form, account: e.target.value })} error={save.fieldErrors.account} />
        </div>
        <TextField label={t('payout.name')} value={form.account_name} onChange={(e) => setForm({ ...form, account_name: e.target.value })} error={save.fieldErrors.account_name} />
        <Button className="self-start" variant="inverse" label={t('common.save')} loading={save.isPending} disabled={!saved || same} onClick={() => save.mutate(form)} />
      </div>
    </SettingsSection>
  )
}
