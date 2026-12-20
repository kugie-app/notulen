import { createFileRoute, Link } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { useT } from '@notulen/i18n'
import { Badge, Button, Divider, PageHeading, Switch, Textarea, TextField } from '@notulen/ui'
import { FieldRow, SettingsPage, SettingsSection, ToggleRow } from '../../../../components/Settings'
import { api, biz } from '../../../../lib/api'
import { can } from '../../../../lib/grants'
import { useSave } from '../../../../lib/mutation'
import { qk, useBusiness } from '../../../../lib/queries'
import type { BusinessProfile, InvoiceSettings } from '../../../../lib/types'

export const Route = createFileRoute('/b/$businessId/settings/invoice')({ component: InvoicePage })

/** Invoice defaults (stored as a free-form object) and Pro branding. */
function InvoicePage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const business = useBusiness(businessId).data
  const editable = can(business?.grants, 'settings', 'edit')
  const pro = Boolean(business?.is_pro)
  const [s, setS] = useState<InvoiceSettings>({})
  const [domain, setDomain] = useState('')
  const [sender, setSender] = useState('')
  useEffect(() => {
    if (!business) return
    setS(business.invoice_settings ?? {})
    setDomain(business.custom_domain)
    setSender(business.sender_email)
  }, [business])

  const optimistic = (patch: (b: BusinessProfile) => Partial<BusinessProfile>) => ({
    queryKey: () => qk.business(businessId),
    update: (old: unknown) => (old ? { ...(old as BusinessProfile), ...patch(old as BusinessProfile) } : old),
  })
  const saveInvoice = useSave({
    mutationFn: (v: InvoiceSettings) => api.put<BusinessProfile>(biz(businessId, '/invoice-settings'), v),
    optimistic: optimistic(() => ({ invoice_settings: s })),
    success: 'settings.saved',
  })
  const saveBrand = useSave({
    mutationFn: (v: { custom_domain: string; sender_email: string }) => api.put<BusinessProfile>(biz(businessId, '/branding'), v),
    optimistic: optimistic(() => ({ custom_domain: domain, sender_email: sender })),
    success: 'settings.saved',
  })
  const set = <K extends keyof InvoiceSettings>(k: K, v: InvoiceSettings[K]) => setS((x) => ({ ...x, [k]: v }))

  const proBadge = !pro && <Badge tone="ink">{t('plan.pro')}</Badge>
  const upgrade = !pro && (
    <Link to="/b/$businessId/settings/plan" params={{ businessId }} className="text-[13px] font-medium text-ink hover:underline">
      {t('pro.nudge.action')}
    </Link>
  )

  return (
    <SettingsPage>
      <PageHeading title={t('settings.invoice')} subtitle={t('settings.invoice.subtitle')} />
      <fieldset disabled={!editable} className="contents">
        <SettingsSection
          title={t('settings.invoice.defaults')}
          actions={editable && <Button size="sm" label={t('common.save')} loading={saveInvoice.isPending} onClick={() => saveInvoice.mutate(s)} />}
        >
          <FieldRow>
            <TextField
              label={t('settings.invoice.terms')}
              helper={t('settings.invoice.terms.help')}
              numeric
              inputMode="numeric"
              value={s.terms_days === undefined ? '' : String(s.terms_days)}
              onChange={(e) => set('terms_days', e.target.value === '' ? undefined : Number(e.target.value.replace(/\D/g, '')))}
              end={t('settings.invoice.days')}
            />
            <div />
          </FieldRow>
          <Textarea label={t('settings.invoice.payment')} helper={t('settings.invoice.payment.help')} rows={3} value={s.payment_instructions ?? ''} onChange={(e) => set('payment_instructions', e.target.value)} />
          <Textarea label={t('settings.invoice.footer')} rows={2} value={s.footer_note ?? ''} onChange={(e) => set('footer_note', e.target.value)} />
          <ToggleRow title={t('settings.invoice.showLogo')} description={business?.logo_key ? undefined : t('settings.invoice.showLogo.none')} control={<Switch checked={s.show_logo ?? true} onChange={(v) => set('show_logo', v)} disabled={!editable} label={t('settings.invoice.showLogo')} />} />
          <ToggleRow
            title={
              <span className="flex items-center gap-2">
                {t('settings.invoice.hideBranding')} {proBadge}
              </span>
            }
            description={pro ? t('settings.invoice.hideBranding.help') : t('settings.invoice.hideBranding.free')}
            control={<Switch checked={pro && Boolean(s.hide_notulen_branding)} onChange={(v) => set('hide_notulen_branding', v)} disabled={!editable || !pro} label={t('settings.invoice.hideBranding')} />}
          />
        </SettingsSection>
        <Divider />
        <SettingsSection
          title={
            <span className="flex items-center gap-2">
              {t('settings.brand')} {proBadge}
            </span>
          }
          description={t('settings.brand.subtitle')}
          actions={pro ? editable && <Button size="sm" label={t('common.save')} loading={saveBrand.isPending} onClick={() => saveBrand.mutate({ custom_domain: domain, sender_email: sender })} /> : upgrade}
        >
          <FieldRow>
            <TextField label={t('settings.brand.domain')} placeholder="tagihan.usahaanda.co.id" value={domain} onChange={(e) => setDomain(e.target.value)} disabled={!pro} helper={t('settings.brand.domain.help')} />
            <TextField label={t('settings.brand.sender')} type="email" placeholder="tagihan@usahaanda.co.id" value={sender} onChange={(e) => setSender(e.target.value)} disabled={!pro} />
          </FieldRow>
        </SettingsSection>
      </fieldset>
    </SettingsPage>
  )
}
