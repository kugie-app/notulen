import { useEffect, useMemo, useState } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { Button, Checkbox, Combobox, Dialog, Select, TextField, Textarea } from '@notulen/ui'
import { api, biz } from '../lib/api'
import { accountName } from '../lib/ledger'
import { useSave } from '../lib/mutation'
import { qk } from '../lib/queries'
import { ACCOUNT_CATEGORIES, type AccountCategory, type AccountWithBalance } from '../lib/types'

interface Form {
  code: string
  name: string
  name_en: string
  category: AccountCategory
  parent_id: string | null
  is_header: boolean
  description: string
  bank_name: string
  bank_account_number: string
  bank_account_holder: string
  is_archived: boolean
}

const blank: Form = {
  code: '',
  name: '',
  name_en: '',
  category: 'expense',
  parent_id: null,
  is_header: false,
  description: '',
  bank_name: '',
  bank_account_number: '',
  bank_account_holder: '',
  is_archived: false,
}

/** Create or edit an account. Category is fixed once created (the server keeps it). */
export function AccountDialog({
  businessId,
  open,
  onClose,
  account,
  accounts,
  canDelete,
}: {
  businessId: string
  open: boolean
  onClose: () => void
  /** The account to edit; null to create */
  account: AccountWithBalance | null
  accounts: AccountWithBalance[]
  canDelete: boolean
}) {
  const t = useT()
  const { locale } = useLocale()
  const [f, setF] = useState<Form>(blank)
  useEffect(() => {
    if (!open) return
    setF(account ? { ...blank, ...pick(account) } : blank)
  }, [open, account])
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((x) => ({ ...x, [k]: v }))

  const key = qk.accounts(businessId)
  const create = useSave({
    mutationFn: (v: Form, ctx) => api.post<AccountWithBalance>(biz(businessId, '/accounts'), v, ctx),
    optimistic: {
      queryKey: () => key,
      update: (old, v) => [...((old as AccountWithBalance[] | undefined) ?? []), { ...v, id: `tmp-${v.code}`, business_id: businessId, balance: '0', normal_debit: true, type_code: '', created_at: '', updated_at: '' }],
    },
    invalidate: () => [['biz', businessId, 'ledger']],
    success: 'accounts.saved',
    quietCodes: ['code_taken'],
    onSuccess: onClose,
  })
  const update = useSave({
    mutationFn: (v: Form) => api.patch<AccountWithBalance>(biz(businessId, `/accounts/${account!.id}`), v),
    optimistic: {
      queryKey: () => key,
      update: (old, v) => ((old as AccountWithBalance[] | undefined) ?? []).map((a) => (a.id === account?.id ? { ...a, ...v } : a)),
    },
    invalidate: () => [['biz', businessId, 'ledger']],
    success: 'accounts.saved',
    quietCodes: ['code_taken'],
    onSuccess: onClose,
  })
  const remove = useSave({
    mutationFn: () => api.delete(biz(businessId, `/accounts/${account!.id}`)),
    optimistic: { queryKey: () => key, update: (old) => ((old as AccountWithBalance[] | undefined) ?? []).filter((a) => a.id !== account?.id) },
    invalidate: () => [['biz', businessId, 'ledger']],
    success: 'accounts.deleted',
    onSuccess: onClose,
  })
  const save = account ? update : create
  const errs = save.fieldErrors
  const codeTaken = (save.error as { code?: string } | null)?.code === 'code_taken'

  const parentOptions = useMemo(
    () =>
      accounts
        .filter((a) => a.id !== account?.id && !a.id.startsWith('tmp-'))
        .sort((a, b) => a.code.localeCompare(b.code))
        .map((a) => ({ value: a.id, label: accountName(a, locale), hint: a.code })),
    [accounts, account, locale],
  )

  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={account ? t('accounts.edit') : t('accounts.new')}
      footer={
        <>
          {account && canDelete && (
            <Button variant="ghost" className="mr-auto !text-negative" label={t('common.delete')} loading={remove.isPending} onClick={() => remove.mutate()} />
          )}
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} onClick={() => save.mutate(f)} />
        </>
      }
    >
      <div className="flex gap-3">
        <TextField fieldClassName="w-36" label={t('accounts.code')} numeric value={f.code} onChange={(e) => set('code', e.target.value)} error={errs.code ?? (codeTaken ? t('error.code_taken') : undefined)} autoFocus />
        <TextField fieldClassName="flex-1" label={t('accounts.name')} value={f.name} onChange={(e) => set('name', e.target.value)} error={errs.name} />
      </div>
      <TextField label={t('accounts.nameEn')} value={f.name_en} onChange={(e) => set('name_en', e.target.value)} helper={t('accounts.nameEn.help')} />
      <div className="flex gap-3">
        <Select
          className="flex-1"
          label={t('accounts.category')}
          value={f.category}
          onChange={(v) => set('category', v)}
          disabled={Boolean(account)}
          helper={account ? t('accounts.category.locked') : undefined}
          error={errs.category}
          options={ACCOUNT_CATEGORIES.map((c) => ({ value: c, label: t(`category.${c}`) }))}
        />
        <Combobox className="flex-1" label={t('accounts.parent')} value={f.parent_id} onChange={(v) => set('parent_id', v)} options={parentOptions} placeholder={t('accounts.parent.none')} error={errs.parent_id} />
      </div>
      {f.category === 'cash_bank' && !f.is_header && (
        <div className="flex gap-3">
          <TextField fieldClassName="flex-1" label={t('accounts.bankName')} value={f.bank_name} onChange={(e) => set('bank_name', e.target.value)} />
          <TextField fieldClassName="flex-1" label={t('accounts.bankNumber')} numeric value={f.bank_account_number} onChange={(e) => set('bank_account_number', e.target.value)} />
          <TextField fieldClassName="flex-1" label={t('accounts.bankHolder')} value={f.bank_account_holder} onChange={(e) => set('bank_account_holder', e.target.value)} />
        </div>
      )}
      <Textarea label={t('accounts.description')} rows={2} value={f.description} onChange={(e) => set('description', e.target.value)} />
      <div className="flex flex-col gap-3">
        <Checkbox checked={f.is_header} onChange={(v) => set('is_header', v)} label={t('accounts.isHeader')} description={t('accounts.isHeader.help')} />
        {account && <Checkbox checked={f.is_archived} onChange={(v) => set('is_archived', v)} label={t('accounts.archive')} description={t('accounts.archive.help')} />}
      </div>
    </Dialog>
  )
}

function pick(a: AccountWithBalance): Form {
  return {
    code: a.code,
    name: a.name,
    name_en: a.name_en,
    category: a.category,
    parent_id: a.parent_id,
    is_header: a.is_header,
    description: a.description,
    bank_name: a.bank_name,
    bank_account_number: a.bank_account_number,
    bank_account_holder: a.bank_account_holder,
    is_archived: a.is_archived,
  }
}
