import { useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { Button, Checkbox, Dialog, EmptyState, PageHeading, PageSpinner, Select, TextField } from '@notulen/ui'
import { SettingsPage } from '../../../../components/Settings'
import { api, biz } from '../../../../lib/api'
import { can } from '../../../../lib/grants'
import { useSave } from '../../../../lib/mutation'
import { useBusiness, useMembers } from '../../../../lib/queries'
import { rmbKeys, useDepartments, type Department } from '../../../../lib/reimbursements'

export const Route = createFileRoute('/b/$businessId/settings/departments')({ component: Departments })

type Draft = Pick<Department, 'name' | 'head_user_id' | 'member_ids'> & { id?: string }

function Departments() {
  const { businessId } = Route.useParams()
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const canEdit = can(grants, 'settings', 'edit')
  const list = useDepartments(businessId)
  const [draft, setDraft] = useState<Draft | null>(null)
  if (!list.data) return <PageSpinner />
  return (
    <SettingsPage>
      <PageHeading title={t('settings.departments')} subtitle={t('departments.subtitle')} actions={canEdit && <Button size="sm" label={t('departments.add')} onClick={() => setDraft({ name: '', head_user_id: null, member_ids: [] })} />} />
      <div className="rounded-[10px] border border-border">
        {list.data.length === 0 && <EmptyState title={t('departments.empty')} description={t('departments.emptyBody')} />}
        {list.data.map((d) => (
          <div key={d.id} className="flex items-center gap-4 border-b border-border px-4 py-3 last:border-b-0">
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              <p className="truncate text-[14px] font-medium text-ink">{d.name}</p>
              <p className="text-[13px] text-ink-dim">
                {d.head_name ? `${t('departments.head')}: ${d.head_name}` : <span className="text-warning">{t('departments.head.none')}</span>} · {t('departments.memberCount', { n: d.member_ids.length })}
              </p>
            </div>
            {canEdit && <Button size="sm" variant="ghost" label={t('common.edit')} onClick={() => setDraft(d)} />}
          </div>
        ))}
      </div>
      {draft && <DepartmentDialog businessId={businessId} initial={draft} all={list.data} onClose={() => setDraft(null)} />}
    </SettingsPage>
  )
}

function DepartmentDialog({ businessId, initial, all, onClose }: { businessId: string; initial: Draft; all: Department[]; onClose: () => void }) {
  const t = useT()
  const members = useMembers(businessId).data ?? []
  const [form, setForm] = useState<Draft>({ id: initial.id, name: initial.name, head_user_id: initial.head_user_id, member_ids: initial.member_ids })
  const [removing, setRemoving] = useState(false)
  const invalidate = () => [rmbKeys.departments(businessId), rmbKeys.all(businessId)]
  const save = useSave({
    mutationFn: ({ id, ...body }: Draft) => (id ? api.put(biz(businessId, `/departments/${id}`), body) : api.post(biz(businessId, '/departments'), body)),
    invalidate,
    success: 'departments.saved',
    onSuccess: onClose,
  })
  const remove = useSave({ mutationFn: (id: string) => api.delete(biz(businessId, `/departments/${id}`)), invalidate, success: 'departments.archived', onSuccess: onClose })
  const NONE = 'none'
  const name = (m: { name: string; email: string }) => m.name || m.email
  if (removing)
    return (
      <Dialog
        open
        onClose={() => setRemoving(false)}
        size="sm"
        title={`${t('common.delete')} ${initial.name}?`}
        description={t('departments.archive.body')}
        footer={
          <>
            <Button variant="ghost" label={t('common.cancel')} onClick={() => setRemoving(false)} />
            <Button variant="danger" label={t('common.delete')} loading={remove.isPending} onClick={() => remove.mutate(form.id!)} />
          </>
        }
      />
    )
  return (
    <Dialog
      open
      onClose={onClose}
      title={t(form.id ? 'departments.edit' : 'departments.add')}
      footer={
        <>
          {form.id && <Button className="mr-auto" variant="ghost" label={t('common.delete')} onClick={() => setRemoving(true)} />}
          <Button variant="ghost" label={t('common.cancel')} onClick={onClose} />
          <Button label={t('common.save')} loading={save.isPending} disabled={!form.name.trim()} onClick={() => save.mutate(form)} />
        </>
      }
    >
      <TextField data-autofocus label={t('departments.name')} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} error={save.fieldErrors.name} />
      <Select
        label={t('departments.head')}
        value={form.head_user_id ?? NONE}
        onChange={(v) => setForm({ ...form, head_user_id: v === NONE ? null : v })}
        options={[{ value: NONE, label: t('departments.head.none') }, ...members.map((m) => ({ value: m.user_id, label: name(m) }))]}
        error={save.fieldErrors.head_user_id}
      />
      <div className="flex flex-col gap-2">
        <p className="text-[13px] font-medium text-ink">{t('departments.members')}</p>
        <div className="flex max-h-56 flex-col gap-2.5 overflow-y-auto rounded-[8px] border border-border p-3">
          {members.map((m) => {
            const other = all.find((d) => d.id !== form.id && d.member_ids.includes(m.user_id))
            return (
              <Checkbox
                key={m.user_id}
                checked={form.member_ids.includes(m.user_id)}
                onChange={(on) => setForm({ ...form, member_ids: on ? [...form.member_ids, m.user_id] : form.member_ids.filter((x) => x !== m.user_id) })}
                label={name(m)}
                description={other ? t('departments.moves', { name: other.name }) : undefined}
              />
            )
          })}
        </div>
        {save.fieldErrors.member_ids && <p className="text-[12px] text-negative">{save.fieldErrors.member_ids}</p>}
      </div>
    </Dialog>
  )
}
