import { createFileRoute, redirect } from '@tanstack/react-router'
import { API_URL } from '../lib/env'
import { safeNext, safeRedirect } from '../lib/session'

/**
 * The API's OAuth authorize endpoint sends signed-out people to
 * {APP_BASE_URL}/sign-in?next=<authorize URL>. Forward to the real page.
 */
export const Route = createFileRoute('/sign-in')({
  validateSearch: (s: Record<string, unknown>): { next?: string; redirect?: string } => ({ next: safeNext(s.next, API_URL), redirect: safeRedirect(s.redirect) }),
  beforeLoad: ({ search }) => {
    throw redirect({ to: '/auth/sign-in', search: { next: search.next, redirect: search.redirect } })
  },
})
