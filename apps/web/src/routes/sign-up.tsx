import { createFileRoute, redirect } from '@tanstack/react-router'
import { safeRedirect } from '../lib/session'

/** Short link for people who type /sign-up. Forward to the real page. */
export const Route = createFileRoute('/sign-up')({
  validateSearch: (s: Record<string, unknown>): { redirect?: string } => ({ redirect: safeRedirect(s.redirect) }),
  beforeLoad: ({ search }) => {
    throw redirect({ to: '/auth/sign-up', search: { redirect: search.redirect } })
  },
})
