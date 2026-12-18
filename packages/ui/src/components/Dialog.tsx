import { Dialog as HDialog, DialogBackdrop, DialogPanel, DialogTitle } from '@headlessui/react'
import type { ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { cx } from '../lib/cx'

function CloseButton({ onClose }: { onClose: () => void }) {
  const t = useT()
  return (
    <button type="button" onClick={onClose} aria-label={t('common.close')} className="flex size-7 items-center justify-center rounded-[6px] text-ink-dim hover:bg-raised">
      <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden>
        <path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
      </svg>
    </button>
  )
}

/** Centred modal dialog. Footer holds the actions, right aligned. */
export function Dialog({
  open,
  onClose,
  title,
  description,
  children,
  footer,
  size = 'md',
}: {
  open: boolean
  onClose: () => void
  title: ReactNode
  description?: ReactNode
  children?: ReactNode
  footer?: ReactNode
  size?: 'sm' | 'md' | 'lg'
}) {
  return (
    <HDialog open={open} onClose={onClose} className="relative z-50">
      <DialogBackdrop transition className="fixed inset-0 bg-ink/30 transition-opacity duration-150 data-[closed]:opacity-0" />
      <div className="fixed inset-0 flex items-start justify-center overflow-y-auto p-4 pt-[12vh]">
        <DialogPanel
          transition
          className={cx(
            'flex w-full flex-col rounded-[12px] border border-border bg-surface font-sans shadow-[var(--shadow-pop)] transition duration-150 data-[closed]:translate-y-1 data-[closed]:opacity-0',
            size === 'sm' ? 'max-w-sm' : size === 'lg' ? 'max-w-2xl' : 'max-w-lg',
          )}
        >
          <div className="flex items-start gap-3 px-6 pt-5 pb-1">
            <div className="flex flex-1 flex-col gap-1">
              <DialogTitle className="text-[16px] font-semibold text-ink">{title}</DialogTitle>
              {description && <p className="text-[13px] leading-[18px] text-ink-dim">{description}</p>}
            </div>
            <CloseButton onClose={onClose} />
          </div>
          {children && <div className="flex flex-col gap-4 px-6 py-4">{children}</div>}
          {footer && <div className="flex justify-end gap-2 border-t border-border px-6 py-4">{footer}</div>}
        </DialogPanel>
      </div>
    </HDialog>
  )
}

/** Panel that slides in from the right, for details and long forms. */
export function Drawer({
  open,
  onClose,
  title,
  children,
  footer,
  width = 480,
}: {
  open: boolean
  onClose: () => void
  title: ReactNode
  children?: ReactNode
  footer?: ReactNode
  width?: number
}) {
  return (
    <HDialog open={open} onClose={onClose} className="relative z-50">
      <DialogBackdrop transition className="fixed inset-0 bg-ink/20 transition-opacity duration-150 data-[closed]:opacity-0" />
      <div className="fixed inset-y-0 right-0 flex max-w-full">
        <DialogPanel
          transition
          style={{ width }}
          className="flex h-full max-w-full flex-col border-l border-border bg-surface font-sans shadow-[var(--shadow-pop)] transition duration-200 data-[closed]:translate-x-8 data-[closed]:opacity-0"
        >
          <div className="flex h-[52px] shrink-0 items-center gap-3 border-b border-border px-6">
            <DialogTitle className="flex-1 text-[14px] font-semibold text-ink">{title}</DialogTitle>
            <CloseButton onClose={onClose} />
          </div>
          <div className="flex flex-1 flex-col gap-4 overflow-y-auto px-6 py-5">{children}</div>
          {footer && <div className="flex justify-end gap-2 border-t border-border px-6 py-4">{footer}</div>}
        </DialogPanel>
      </div>
    </HDialog>
  )
}
