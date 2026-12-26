import { useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { Button, Combobox, Dialog, EmptyState, PageHeading, PageSpinner, TextField } from '@notulen/ui'
import { SettingsPage } from '../../../../components/Settings'
import { api, biz } from '../../../../lib/api'
import { can } from '../../../../lib/grants'
import { useAccountOptions } from '../../../../lib/ledger'
import { useSave } from '../../../../lib/mutation'
import { useBusiness } from '../../../../lib/queries'
import { postable, rmbKeys, useExpenseCategories, type ExpenseCategory } from '../../../../lib/reimbursements'

export const Route = createFileRoute('/b/$businessId/settings/categories')({ component: Categories })

type Draft = { id?: string; name: string; account_id: string | null }

function Categories() {
  const { businessId } = Route.useParams()
  const t = useT()
  const canEdit = can(useBusiness(businessId).data?.grants, 'settings', 'edit')
  const list = useExpenseCategories(businessId)
  const [draft, setDraft] = useState<Draft | null>(null)
  if (!list.data) return <PageSpinner />
  const edit = (c: ExpenseCategory) => setDraft({ id: c.id, name: c.name, account_id: c.account_id ?? null })
  return (
    <SettingsPage>
      <PageHeading title={t('settings.categories')} subtitle={t('categories.subtitle')} actions={canEdit && <Button size="sm" label={t('categories.add')} onClick={() => setDraft({ name: '', account_id: null })} />} />
      <div className="rounded-[10px] border border-border">
        {list.data.length === 0 && <EmptyState title={t('categories.empty')} />}
        {list.data.map((c) => (
          <div key={c.id} className="flex items-center gap-4 border-b border-border px-4 py-2.5 last:border-b-0">
            <p className="min-w-0 flex-1 truncate text-[14px] font-medium text-ink">{c.name}</p>
            <p className="min-w-0 flex-1 truncate text-[13px] text-ink-dim">
              <span className="font-mono">{c.account_code}</span> {c.account_name}
            </p>
            {canEdit && <Button size="sm" variant="ghost" label={t('common.edit')} onClick={() => edit(c)} />}
          </div>
        ))}
      </div>
      {draft && <CategoryDialog businessId={businessId} initial={draft} onClose={() => setDraft(null)} />}
    </SettingsPage>
  )
}

function CategoryDialog({ businessId, initial, onClose }: { businessId: string; initial: Draft; onClose: () => void }) {
  const t = useT()
  const [form, setForm] = useState(initial)
  const accounts = useAccountOptions(businessId, postable)
  const invalidate = () => [rmbKeys.categories(businessId), rmbKeys.options(businessId)]
  const save = useSave({
    mutationFn: ({ id, ...body }: Draft) => (id ? api.put(biz(businessId, `/expense-categories/${id}`), body) : api.post(biz(businessId, '/expense-categories'), body)),
    invalidate,
    success: 'categories.saved',
    onSuccess: onClose,
  })
  const remove = useSave({ mutationFn: (id: string) => api.delete(biz(businessId, `/expense-categories/${id}`)), invalidate, success: 'categories.archived', onSuccess: onClose })
  return (
    <Dialog
      open
      onClose={onClose}
      title={t(form.id ? 'categories.edit' : 'categories.add')}
      footer={
        <>
          {form.id && <Button className="mr-auto" variant="ghost" label={t('common.delete')} loading={remove.isPending} onClick={() => remove.mutate(form.id!)} />}
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} disabled={!form.name.trim() || !form.account_id} onClick={() => save.mutate(form)} />
        </>
      }
    >
      <TextField data-autofocus label={t('categories.name')} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} error={save.fieldErrors.name} />
      <Combobox label={t('categories.account')} value={form.account_id} onChange={(v) => setForm({ ...form, account_id: v })} options={accounts.options} error={save.fieldErrors.account_id} />
    </Dialog>
  )
}
