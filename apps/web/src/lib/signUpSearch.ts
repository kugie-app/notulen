import { safeRedirect } from './redirects'

export interface SignUpSearch {
  /** An app path to go to afterwards. */
  redirect?: string
  /** Fill in the form, for people who already gave these on the marketing site. */
  email?: string
  company?: string
}

/** The router reads ?company=212 as a number, so numbers count as text here. */
function text(v: unknown, max: number): string | undefined {
  if (typeof v !== 'string' && typeof v !== 'number') return undefined
  return String(v).trim().slice(0, max) || undefined
}

/** The search params of /sign-up and /auth/sign-up. */
export function signUpSearch(s: Record<string, unknown>): SignUpSearch {
  return { redirect: safeRedirect(s.redirect), email: text(s.email, 254), company: text(s.company, 200) }
}
