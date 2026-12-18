import type { MessageKey } from '@notulen/i18n'
import { useT } from '@notulen/i18n'
import { EmptyState, PageContent, TopBar } from '@notulen/ui'

/** Placeholder for modules that are not built yet. Replace the route's component when the module lands. */
export function ComingSoon({ title }: { title: MessageKey }) {
  const t = useT()
  return (
    <>
      <TopBar title={t(title)} />
      <PageContent>
        <EmptyState
          title={t('comingSoon.title', { module: t(title) })}
          description={t('comingSoon.body')}
          icon={
            <svg width="18" height="18" viewBox="0 0 16 16" fill="none" aria-hidden>
              <path d="M8 2.5a5.5 5.5 0 100 11 5.5 5.5 0 000-11zM8 5v3.2l2 1.3" stroke="#6D6C6B" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          }
        />
      </PageContent>
    </>
  )
}
