import { createFileRoute, redirect } from '@tanstack/react-router'
import { signUpSearch } from '../lib/signUpSearch'

/** Short link used by the marketing site and people who type /sign-up. Forward to the real page with what was filled in. */
export const Route = createFileRoute('/sign-up')({
  validateSearch: signUpSearch,
  beforeLoad: ({ search }) => {
    throw redirect({ to: '/auth/sign-up', search })
  },
})
