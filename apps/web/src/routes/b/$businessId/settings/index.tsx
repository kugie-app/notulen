import { createFileRoute } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import { useT } from '@notulen/i18n'
import { Button, DateInput, Divider, PageHeading, Select, Switch, Textarea, TextField } from '@notulen/ui'
import { LogoField } from '../../../../components/LogoField'
import { FieldRow, SettingsPage, SettingsSection, ToggleRow } from '../../../../components/Settings'
import { api, biz } from '../../../../lib/api'
import { dateOnly } from '../../../../lib/dates'
import { can } from '../../../../lib/grants'
import { useSave } from '../../../../lib/mutation'
import { qk, useBusiness } from '../../../../lib/queries'
import type { BusinessProfile } from '../../../../lib/types'

export const Route = createFileRoute('/b/$businessId/settings/')({
  // ?logo=true (from the command palette) scrolls to the logo.
  validateSearch: (s: Record<string, unknown>): { logo?: boolean } => ({ logo: s.logo === true || s.logo === 'true' ? true : undefined }),
  component: Profile,
})

type Form = Pick<BusinessProfile, 'name' | 'legal_name' | 'npwp' | 'nitku' | 'is_pkp' | 'address' | 'city' | 'phone' | 'email' | 'fiscal_year_start' | 'locale'> & { pkp_since: string }

function toForm(b: BusinessProfile): Form {
  return {
    name: b.name,
    legal_name: b.legal_name,
    npwp: b.npwp,
    nitku: b.nitku,
    is_pkp: b.is_pkp,
    pkp_since: dateOnly(b.pkp_since),
    address: b.address,
    city: b.city,
    phone: b.phone,
    email: b.email,
    fiscal_year_start: b.fiscal_year_start,
    locale: b.locale,
  }
}

const digits = (s: string) => s.replace(/\D/g, '')

/** Paper G2: business profile and tax identity. */
function Profile() {
  const { businessId } = Route.useParams()
  const t = useT()
  const business = useBusiness(businessId).data
  const editable = can(business?.grants, 'settings', 'edit')
  const [f, setF] = useState<Form | null>(null)
  useEffect(() => {
    if (business) setF(toForm(business))
  }, [business])
  const logoFocus = Route.useSearch().logo
  const logoRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (logoFocus && f) logoRef.current?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  }, [logoFocus, f])
  const save = useSave({
    mutationFn: (v: Form) => api.patch<BusinessProfile>(biz(businessId, '/'), { ...v, pkp_since: v.is_pkp && v.pkp_since ? v.pkp_since : null }),
    optimistic: { queryKey: () => qk.business(businessId), update: (old, v) => (old ? { ...(old as BusinessProfile), ...v, pkp_since: v.pkp_since || null } : old) },
    invalidate: () => [qk.me],
    success: 'settings.saved',
  })
  if (!f) return null
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF({ ...f, [k]: v })
  const e = save.fieldErrors
  const months = Array.from({ length: 12 }, (_, i) => ({ value: String(i + 1), label: t(`month.${i + 1}` as 'month.1') }))

  return (
    <SettingsPage>
      <PageHeading
        title={t('settings.profile')}
        subtitle={t('settings.profile.subtitle')}
        actions={editable && <Button label={t('common.save')} loading={save.isPending} onClick={() => save.mutate(f)} />}
      />
      {business && (
        <div ref={logoRef} className={logoFocus ? 'rounded-[12px] ring-2 ring-highlight ring-offset-8 ring-offset-surface' : undefined}>
          <SettingsSection title={t('settings.logo')}>
            <LogoField businessId={businessId} business={business} editable={editable} />
          </SettingsSection>
        </div>
      )}
      <Divider />
      <fieldset disabled={!editable} className="contents">
        <SettingsSection title={t('settings.profile.identity')}>
          <FieldRow>
            <TextField label={t('business.name')} value={f.name} onChange={(ev) => set('name', ev.target.value)} error={e.name} />
            <TextField label={t('settings.legalName')} helper={t('settings.legalName.help')} value={f.legal_name} onChange={(ev) => set('legal_name', ev.target.value)} />
          </FieldRow>
          <Textarea label={t('settings.address')} rows={2} value={f.address} onChange={(ev) => set('address', ev.target.value)} />
          <FieldRow>
            <TextField label={t('settings.city')} value={f.city} onChange={(ev) => set('city', ev.target.value)} />
            <TextField label={t('settings.phone')} type="tel" value={f.phone} onChange={(ev) => set('phone', ev.target.value)} />
          </FieldRow>
          <FieldRow>
            <TextField label={t('settings.email')} type="email" value={f.email} onChange={(ev) => set('email', ev.target.value)} error={e.email} />
            <Select
              label={t('settings.fiscalYearStart')}
              value={String(f.fiscal_year_start)}
              onChange={(v) => set('fiscal_year_start', Number(v))}
              options={months}
              disabled={!editable}
            />
          </FieldRow>
        </SettingsSection>
        <Divider />
        <SettingsSection title={t('settings.tax')} description={t('settings.tax.subtitle')}>
          <FieldRow>
            <TextField
              label={t('settings.npwp')}
              helper={t('settings.npwp.help')}
              numeric
              inputMode="numeric"
              maxLength={16}
              value={f.npwp}
              onChange={(ev) => set('npwp', digits(ev.target.value))}
              error={e.npwp}
            />
            <TextField
              label={t('settings.nitku')}
              helper={t('settings.nitku.help')}
              numeric
              inputMode="numeric"
              maxLength={22}
              value={f.nitku}
              onChange={(ev) => set('nitku', digits(ev.target.value))}
              error={e.nitku}
            />
          </FieldRow>
          <ToggleRow
            title={t('settings.pkp')}
            description={t('settings.pkp.help')}
            control={<Switch checked={f.is_pkp} onChange={(v) => set('is_pkp', v)} disabled={!editable} label={t('settings.pkp')} />}
          />
          {f.is_pkp && <DateInput className="w-56" label={t('settings.pkpSince')} value={f.pkp_since} onChange={(v) => set('pkp_since', v)} error={e.pkp_since} />}
        </SettingsSection>
      </fieldset>
    </SettingsPage>
  )
}
