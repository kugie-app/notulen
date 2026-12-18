import { redirect } from '@tanstack/react-router'
import type { QueryClient } from '@tanstack/react-query'
import { api, isApiError } from './api'
import { clearCollections } from './collections'
import { meQuery } from './queries'
import type { Me } from './types'

const LAST_BUSINESS = 'notulen.business'

export function rememberBusiness(id: string) {
  try {
    localStorage.setItem(LAST_BUSINESS, id)
  } catch {
    /* storage blocked */
  }
}

export function lastBusiness(me: Me): string | undefined {
  let saved: string | null = null
  try {
    saved = localStorage.getItem(LAST_BUSINESS)
  } catch {
    /* storage blocked */
  }
  return me.businesses.find((b) => b.id === saved)?.id ?? me.businesses[0]?.id
}

/** For beforeLoad: the signed-in user, or a redirect to sign-in that comes back here. */
export async function requireMe(queryClient: QueryClient, href: string): Promise<Me> {
  try {
    return await queryClient.ensureQueryData(meQuery)
  } catch (e) {
    if (isApiError(e) && e.status === 401) throw redirect({ to: '/auth/sign-in', search: { redirect: href } })
    throw e
  }
}

/** For beforeLoad on auth pages: the user if signed in, otherwise null. */
export async function optionalMe(queryClient: QueryClient): Promise<Me | null> {
  try {
    return await queryClient.ensureQueryData(meQuery)
  } catch {
    return null
  }
}

export async function signOut(queryClient: QueryClient) {
  try {
    await api.post('/auth/sign-out')
  } finally {
    await clearCollections()
    queryClient.clear()
  }
}

/** Only same-origin paths are followed after sign-in. */
export function safeRedirect(v: unknown): string | undefined {
  return typeof v === 'string' && v.startsWith('/') && !v.startsWith('//') ? v : undefined
}
