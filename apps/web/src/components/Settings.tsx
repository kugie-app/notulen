import type { ReactNode } from 'react'
import { cx } from '@notulen/ui'

/** Paper G2 settings column: 720 wide, 36 between sections, 24/40/56 padding. */
export function SettingsPage({ children, wide = false }: { children: ReactNode; wide?: boolean }) {
  return <div className={cx('flex flex-col gap-9 px-10 pt-6 pb-14', wide ? 'max-w-[1040px]' : 'max-w-[800px]')}>{children}</div>
}

/** One G2 section: 16/600 title, 16 gap. */
export function SettingsSection({ title, description, actions, children }: { title: ReactNode; description?: ReactNode; actions?: ReactNode; children?: ReactNode }) {
  return (
    <section className="flex flex-col gap-4">
      <div className="flex items-start justify-between gap-4">
        <div className="flex flex-col gap-1">
          <p className="text-[16px] leading-5 font-semibold text-ink">{title}</p>
          {description && <p className="text-[13px] leading-[18px] text-ink-dim">{description}</p>}
        </div>
        {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
      </div>
      {children}
    </section>
  )
}

/** A pair of inputs side by side (G2: 12 gap). */
export function FieldRow({ children }: { children: ReactNode }) {
  return <div className="flex gap-3 [&>*]:flex-1">{children}</div>
}

/** G2 toggle row: bordered, 12/14 padding, radius 8. */
export function ToggleRow({ title, description, control }: { title: ReactNode; description?: ReactNode; control: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-4 rounded-[8px] border border-border px-3.5 py-3">
      <div className="flex flex-col gap-0.5">
        <p className="text-[14px] font-medium text-ink">{title}</p>
        {description && <p className="text-[12px] leading-4 text-ink-dim">{description}</p>}
      </div>
      {control}
    </div>
  )
}
