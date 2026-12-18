// Where sign-in may send people afterwards. Pure, so it is unit tested.

/** Only same-origin paths are followed after sign-in ("//host" and "/\\host" are other origins to a browser). */
export function safeRedirect(v: unknown): string | undefined {
  return typeof v === 'string' && v.startsWith('/') && !v.startsWith('//') && !v.includes('\\') ? v : undefined
}

/**
 * Where to go after sign-in when ?next= is given: an app path, or an
 * absolute URL on the API's own origin (the MCP OAuth authorize page sends
 * people here with next=<API URL>). Anything else is dropped.
 */
export function safeNext(v: unknown, apiUrl: string): string | undefined {
  if (typeof v !== 'string' || v === '') return undefined
  const path = safeRedirect(v)
  if (path) return path
  let url: URL
  let api: URL
  try {
    url = new URL(v)
    api = new URL(apiUrl)
  } catch {
    return undefined
  }
  if (url.protocol !== 'https:' && url.protocol !== 'http:') return undefined
  if (url.username || url.password) return undefined
  return url.origin === api.origin ? url.toString() : undefined
}

/** True for a next target that leaves the app (an absolute URL). */
export const isExternal = (target: string) => !target.startsWith('/')
