import { Link, useRouter } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { ActionItem, Card, EmptyState, Spinner } from '@notulen/ui'
import { actionHref, useActions } from '../../lib/actions'
import { useActionText } from './useActionText'

/** The dashboard's "Perlu tindakan" card: the five most urgent open actions from GET /actions. */
export function DashboardActions({ businessId }: { businessId: string }) {
  const t = useT()
  const router = useRouter()
  const text = useActionText()
  const q = useActions(businessId)
  const all = q.data ?? []
  const top = all.slice(0, 5)
  return (
    <Card
      title={t('nav.actions')}
      meta={
        all.length > 0 ? (
          <Link to="/b/$businessId/actions" params={{ businessId }} className="hover:text-ink">
            {all.length > top.length ? t('common.seeAll') : String(all.length)}
          </Link>
        ) : (
          ''
        )
      }
      className="w-[360px] shrink-0"
    >
      {q.isPending ? (
        <div className="flex justify-center py-8">
          <Spinner />
        </div>
      ) : q.error ? (
        <EmptyState className="py-8" title={t('error.title')} description={t('error.loadFailed')} />
      ) : top.length === 0 ? (
        <EmptyState className="py-8" title={t('dashboard.actions.empty')} description={t('dashboard.actions.emptyBody')} />
      ) : (
        top.map((a, i) => {
          const x = text(a)
          const href = actionHref(businessId, a.path)
          const tone = a.tone === 'negative' || a.tone === 'warning' ? a.tone : 'neutral'
          return <ActionItem key={a.key} title={x.title} detail={x.detail} action={x.label} onAction={href ? () => router.history.push(href) : undefined} tone={tone} last={i === top.length - 1} />
        })
      )}
    </Card>
  )
}
