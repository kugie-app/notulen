import { createRootRouteWithContext, Link, Outlet } from '@tanstack/react-router'
import type { QueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useT } from '@notulen/i18n'
import { buttonClasses, EmptyState, useToast } from '@notulen/ui'

export interface RouterContext {
  queryClient: QueryClient
}

export const Route = createRootRouteWithContext<RouterContext>()({
  component: Root,
  notFoundComponent: NotFound,
})

function Root() {
  const { openErrors } = useToast()
  // A failed save is still on screen: warn before the tab closes.
  useEffect(() => {
    if (openErrors === 0) return
    const h = (e: BeforeUnloadEvent) => {
      e.preventDefault()
    }
    window.addEventListener('beforeunload', h)
    return () => window.removeEventListener('beforeunload', h)
  }, [openErrors])
  return <Outlet />
}

function NotFound() {
  const t = useT()
  return (
    <div className="flex min-h-screen items-center justify-center bg-canvas">
      <EmptyState
        title={t('notFound.title')}
        description={t('notFound.body')}
        action={
          <Link to="/" className={buttonClasses({ variant: 'secondary', size: 'sm' })}>
            {t('notFound.home')}
          </Link>
        }
      />
    </div>
  )
}
