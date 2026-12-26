import { createFileRoute } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { useLocale, useT, type Locale } from '@notulen/i18n'
import { Button, PageHeading, SegmentedControl, TextField } from '@notulen/ui'
import { SettingsPage, SettingsSection } from '../../../../components/Settings'
import { PayoutSection } from '../../../../components/reimbursements/PayoutSection'
import { api } from '../../../../lib/api'
import { useSave } from '../../../../lib/mutation'
import { can } from '../../../../lib/grants'
import { qk, useBusiness, useMe } from '../../../../lib/queries'
import type { Me } from '../../../../lib/types'

export const Route = createFileRoute('/b/$businessId/settings/me')({ component: MyAccount })

/** Your name and language. Language is saved on the account (PATCH /auth/me) so it follows you. */
function MyAccount() {
  const { businessId } = Route.useParams()
  const t = useT()
  const grants = useBusiness(businessId).data?.grants
  const { locale, setLocale } = useLocale()
  const me = useMe().data
  const [name, setName] = useState('')
  useEffect(() => setName(me?.user.name ?? ''), [me?.user.name])
  const save = useSave({
    mutationFn: (v: { name: string; locale: Locale }) => api.patch<Me>('/auth/me', v),
    optimistic: { queryKey: () => qk.me, update: (old, v) => (old ? { ...(old as Me), user: { ...(old as Me).user, ...v } } : old) },
    invalidate: () => [qk.me],
  })
  const saveName = useSave({
    mutationFn: (v: { name: string; locale: Locale }) => api.patch<Me>('/auth/me', v),
    optimistic: { queryKey: () => qk.me, update: (old, v) => (old ? { ...(old as Me), user: { ...(old as Me).user, ...v } } : old) },
    success: 'settings.saved',
  })
  return (
    <SettingsPage>
      <PageHeading title={t('settings.me')} subtitle={me?.user.email} />
      <SettingsSection title={t('settings.me.language')} description={t('settings.me.language.help')}>
        <SegmentedControl
          className="self-start"
          value={locale}
          onChange={(l: Locale) => {
            setLocale(l)
            save.mutate({ name: me?.user.name ?? '', locale: l })
          }}
          options={[
            { value: 'id', label: 'Bahasa Indonesia' },
            { value: 'en', label: 'English' },
          ]}
        />
      </SettingsSection>
      <SettingsSection title={t('settings.me.name')}>
        <div className="flex items-end gap-3">
          <TextField fieldClassName="w-80" label={t('auth.name')} value={name} onChange={(e) => setName(e.target.value)} error={saveName.fieldErrors.name} />
          <Button variant="inverse" label={t('common.save')} loading={saveName.isPending} disabled={!name.trim() || name === me?.user.name} onClick={() => saveName.mutate({ name, locale })} />
        </div>
      </SettingsSection>
      {can(grants, 'reimbursements', 'edit') && <PayoutSection businessId={businessId} />}
    </SettingsPage>
  )
}
