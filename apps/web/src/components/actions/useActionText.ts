import { useLocale, useT } from '@notulen/i18n'
import { formatIDR } from '@notulen/ui'
import { knownKind, type ActionView } from '../../lib/actions'

/**
 * Title, detail and button label of an action in the UI language. The server
 * writes them in Indonesian; in English the known kinds are rebuilt from the
 * count and amount, unknown ones fall back to the server's words.
 */
export function useActionText() {
  const t = useT()
  const { locale } = useLocale()
  return (a: ActionView) => {
    const k = knownKind(a.kind)
    const label = k ? t(`actions.do.${k}`) : a.label || t('actions.do.default')
    if (locale === 'id' || !k) return { title: a.title, detail: a.detail, label: locale === 'id' && a.label ? a.label : label, area: k ? t(`actions.area.${k}`) : '' }
    return {
      title: t(`actions.kind.${k}`, { n: a.count ?? 0 }),
      detail: a.amount ? t('actions.detail.total', { amount: formatIDR(a.amount, { fraction: 'never' }) }) : a.detail,
      label,
      area: t(`actions.area.${k}`),
    }
  }
}
