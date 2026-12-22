import { createFileRoute } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { formatDate, useLocale, useT } from '@notulen/i18n'
import { Badge, buttonClasses, cx, PageHeading } from '@notulen/ui'
import { SettingsPage } from '../../../../components/Settings'
import { CONTACT_URL } from '../../../../lib/env'
import { useBusiness } from '../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/settings/plan')({ component: PlanPage })

function gb(bytes: number) {
  return `${Math.round((bytes / 1024 ** 3) * 10) / 10} GB`
}

/** Paper G5: Free vs Pro. Pro is switched on by hand (admin console) after the customer contacts us. */
function PlanPage() {
  const { businessId } = Route.useParams()
  const t = useT()
  const { locale } = useLocale()
  const b = useBusiness(businessId).data
  const pro = Boolean(b?.is_pro)
  const features: Array<{ label: string; free: ReactNode; pro: ReactNode }> = [
    { label: t('plan.f.accounting'), free: '✓', pro: '✓' },
    { label: t('plan.f.users'), free: '✓', pro: '✓' },
    { label: t('plan.f.agent'), free: t('plan.f.agent.free'), pro: t('plan.f.agent.pro') },
    { label: t('plan.f.branding'), free: t('plan.f.branding.free'), pro: t('plan.f.branding.pro') },
    { label: t('plan.f.domain'), free: '–', pro: t('comingSoon.badge') },
    { label: t('plan.f.sender'), free: '–', pro: '✓' },
    { label: t('plan.f.storage'), free: t('plan.f.storage.free'), pro: t('plan.f.storage.pro') },
  ]
  return (
    <SettingsPage wide>
      <PageHeading
        title={t('settings.plan')}
        subtitle={t('plan.headline')}
        actions={<Badge tone={pro ? 'positive' : 'neutral'}>{pro ? t('plan.current.pro', { date: b?.plan_until ? formatDate(b.plan_until, locale, 'long') : '∞' }) : t('plan.current.free')}</Badge>}
      />
      <div className="flex gap-4">
        <PlanCard
          name={t('plan.free')}
          price="Rp0"
          period={t('plan.free.period')}
          blurb={t('plan.free.blurb')}
          current={!pro}
          footer={<p className="text-[13px] text-ink-faint">{!pro ? t('plan.yours') : ''}</p>}
        />
        <PlanCard
          name={t('plan.pro')}
          price="Rp1.490.000"
          period={t('plan.pro.period')}
          blurb={t('plan.pro.blurb')}
          current={pro}
          accent
          footer={
            pro ? (
              <p className="text-[13px] text-ink-faint">{t('plan.yours')}</p>
            ) : CONTACT_URL ? (
              <a href={CONTACT_URL} target="_blank" rel="noreferrer" className={buttonClasses({ fullWidth: true })}>
                {t('plan.contact')}
              </a>
            ) : (
              <p className="text-[13px] text-ink-dim">{t('plan.contact.manual')}</p>
            )
          }
        />
      </div>
      <div className="overflow-hidden rounded-[10px] border border-border">
        <div className="flex h-9 items-center border-b border-border bg-canvas px-5 text-[12px] text-ink-faint">
          <p className="flex-1">{t('plan.compare')}</p>
          <p className="w-48 text-center">{t('plan.free')}</p>
          <p className="w-48 text-center">{t('plan.pro')}</p>
        </div>
        {features.map((f, i) => (
          <div key={f.label} className={cx('flex min-h-11 items-center px-5 text-[14px]', i < features.length - 1 && 'border-b border-border')}>
            <p className="flex-1 text-ink">{f.label}</p>
            <p className="w-48 text-center text-ink-dim">{f.free}</p>
            <p className="w-48 text-center text-ink">{f.pro}</p>
          </div>
        ))}
      </div>
      {b && (
        <p className="text-[13px] text-ink-dim">
          {t('plan.storage', { used: gb(b.storage_used_bytes), limit: gb(b.storage_limit_bytes) })}
        </p>
      )}
      <p className="text-[13px] text-ink-dim">{t('plan.ends')}</p>
    </SettingsPage>
  )
}

function PlanCard({ name, price, period, blurb, current, accent, footer }: { name: string; price: string; period: string; blurb: string; current: boolean; accent?: boolean; footer: ReactNode }) {
  return (
    <div className={cx('flex flex-1 flex-col gap-4 rounded-[10px] border p-6', current ? 'border-ink' : 'border-border', accent && 'bg-canvas')}>
      <div className="flex items-center justify-between">
        <p className="text-[16px] font-semibold text-ink">{name}</p>
      </div>
      <div className="flex items-baseline gap-1.5">
        <p className="font-mono text-[28px] font-semibold tracking-[-0.02em] text-ink">{price}</p>
        <p className="text-[13px] text-ink-dim">{period}</p>
      </div>
      <p className="text-[14px] leading-5 text-ink-dim">{blurb}</p>
      <div className="mt-auto">{footer}</div>
    </div>
  )
}
