import type { ReactNode } from 'react'
import { useLocale, useT } from '@notulen/i18n'
import { NotulenMark, SegmentedControl } from '@notulen/ui'

/** Centred card on the canvas for sign-in, sign-up and the emailed-link pages. */
export function AuthLayout({ title, subtitle, children, footer, wide }: { title: ReactNode; subtitle?: ReactNode; children: ReactNode; footer?: ReactNode; wide?: boolean }) {
  const t = useT()
  const { locale, setLocale } = useLocale()
  return (
    <div className="flex min-h-screen flex-col items-center bg-canvas px-4 py-12 font-sans">
      <div className="mb-8 flex items-center gap-2.5">
        <NotulenMark size={24} />
        <span className="text-[16px] font-semibold tracking-[-0.01em] text-ink">Notulen</span>
      </div>
      <main className={`flex w-full flex-col gap-6 rounded-[12px] border border-border bg-surface p-8 ${wide ? 'max-w-[560px]' : 'max-w-[400px]'}`}>
        <div className="flex flex-col gap-1">
          <h1 className="text-[24px] leading-[30px] font-semibold tracking-[-0.02em] text-ink">{title}</h1>
          {subtitle && <p className="text-[13px] leading-[18px] text-ink-dim">{subtitle}</p>}
        </div>
        {children}
      </main>
      {footer && <div className="mt-5 text-[13px] text-ink-dim">{footer}</div>}
      <div className="mt-8">
        <SegmentedControl
          size="sm"
          aria-label={t('settings.me.language')}
          value={locale}
          onChange={setLocale}
          options={[
            { value: 'id', label: 'Bahasa Indonesia' },
            { value: 'en', label: 'English' },
          ]}
        />
      </div>
    </div>
  )
}

/** A short status message inside the auth card. */
export function Notice({ tone = 'info', children }: { tone?: 'info' | 'error' | 'success'; children: ReactNode }) {
  const cls = tone === 'error' ? 'bg-negative-tint text-negative' : tone === 'success' ? 'bg-positive-tint text-positive' : 'bg-canvas text-ink-dim'
  return (
    <div role={tone === 'error' ? 'alert' : 'status'} className={`rounded-[8px] px-3 py-2.5 text-[13px] leading-[18px] ${cls}`}>
      {children}
    </div>
  )
}
