import { formatDate, useLocale, useT } from '@notulen/i18n'
import { formatIDR } from '@notulen/ui'
import { knownKind, type ActionView } from '../../lib/actions'

/**
 * Title, detail and button label of an action. The server writes them in the
 * language asked for (GET /actions?lang=); the area comes from the kind. A
 * server that sent no title (older API) falls back to words rebuilt from the
 * kind, count and amount.
 */
export function useActionText() {
  const t = useT()
  const { locale } = useLocale()
  return (a: ActionView) => {
    const k = knownKind(a.kind)
    const area = k ? t(`actions.area.${k}`) : ''
    const label = a.label || (k ? t(`actions.do.${k}`) : t('actions.do.default'))
    if (a.title || !k) return { title: a.title, detail: a.detail, label, area }
    return {
      // vat_period_due is keyed by its period ("vat_period_due:2026-11"): name the month.
      title: k === 'vat_period_due' ? t('actions.kind.vat_period_due', { n: formatDate(`${a.key.split(':')[1] ?? ''}-01`, locale, 'monthYear') }) : t(`actions.kind.${k}`, { n: a.count ?? 0 }),
      detail: a.amount ? t('actions.detail.total', { amount: formatIDR(a.amount, { fraction: 'never' }) }) : a.detail,
      label,
      area,
    }
  }
}
