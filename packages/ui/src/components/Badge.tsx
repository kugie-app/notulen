import type { ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { cx } from '../lib/cx'

export type BadgeStatus = 'paid' | 'due' | 'overdue' | 'draft' | 'sent' | 'claimed' | 'accepted' | 'invoiced' | 'expired'
/** Generic tones for badges that are not a document status. */
export type BadgeTone = 'positive' | 'warning' | 'negative' | 'neutral' | 'ink' | 'faint'

const statusTone: Record<BadgeStatus, string> = {
  paid: 'bg-positive-tint text-positive',
  due: 'bg-warning-tint text-warning',
  overdue: 'bg-negative-tint text-negative',
  draft: 'bg-raised text-ink-dim',
  sent: 'bg-raised text-ink',
  claimed: 'bg-surface text-positive !border-dashed !border-positive',
  accepted: 'bg-positive-tint text-positive',
  invoiced: 'bg-raised text-ink',
  expired: 'bg-raised text-ink-faint',
}
const toneClass: Record<BadgeTone, string> = {
  positive: 'bg-positive-tint text-positive',
  warning: 'bg-warning-tint text-warning',
  negative: 'bg-negative-tint text-negative',
  neutral: 'bg-raised text-ink-dim',
  ink: 'bg-raised text-ink',
  faint: 'bg-raised text-ink-faint',
}

/** Status badge from the Paper UI kit. Pass status for documents, or tone + children for anything else. */
export function Badge({ status, tone, label, children, className }: { status?: BadgeStatus; tone?: BadgeTone; label?: ReactNode; children?: ReactNode; className?: string }) {
  const t = useT()
  const cls = status ? statusTone[status] : toneClass[tone ?? 'neutral']
  const text = children ?? label ?? (status ? t(`ui.badge.${status}`) : '')
  return (
    <span className={cx('inline-flex h-[22px] shrink-0 items-center self-start rounded-[6px] border border-transparent px-2 font-sans text-[12px] font-medium whitespace-nowrap', cls, className)}>
      {text}
    </span>
  )
}
