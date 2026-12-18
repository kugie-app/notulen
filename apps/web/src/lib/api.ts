import { API_URL } from './env'

/** Any non-2xx answer from the API, or a network failure (status 0, code "network"). */
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields: Record<string, string>
  constructor(status: number, code: string, message: string, fields?: Record<string, string>) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields ?? {}
  }
  /** Validation error with per-field codes (422 "invalid"). */
  get isInvalid(): boolean {
    return this.code === 'invalid'
  }
}

export function isApiError(e: unknown): e is ApiError {
  return e instanceof ApiError
}

let csrfToken: string | null = null
let csrfInFlight: Promise<string> | null = null

/** The CSRF token for X-CSRF-Token. Fetched once from /auth/csrf, which also sets the cookie. */
export async function getCsrf(force = false): Promise<string> {
  if (csrfToken && !force) return csrfToken
  if (!csrfInFlight) {
    csrfInFlight = fetch(`${API_URL}/api/v1/auth/csrf`, { credentials: 'include' })
      .then(async (r) => {
        if (!r.ok) throw new ApiError(r.status, 'csrf', 'could not get a CSRF token')
        const body = (await r.json()) as { csrf_token: string }
        csrfToken = body.csrf_token
        return csrfToken
      })
      .catch((e: unknown) => {
        throw e instanceof ApiError ? e : new ApiError(0, 'network', 'network error')
      })
      .finally(() => {
        csrfInFlight = null
      })
  }
  return csrfInFlight
}

export type Query = Record<string, string | number | boolean | null | undefined>

export interface RequestOptions {
  query?: Query
  body?: unknown
  /** Sent on POST so a retried save never creates a second record. Generated when missing. */
  idempotencyKey?: string
  signal?: AbortSignal
}

export function newIdempotencyKey(): string {
  return crypto.randomUUID()
}

function buildUrl(path: string, query?: Query): string {
  const url = new URL(`${API_URL}/api/v1${path}`)
  if (query) {
    for (const [k, v] of Object.entries(query)) {
      if (v !== undefined && v !== null && v !== '') url.searchParams.set(k, String(v))
    }
  }
  return url.toString()
}

async function parseError(res: Response): Promise<ApiError> {
  let body: unknown = null
  try {
    body = await res.json()
  } catch {
    /* not JSON */
  }
  const err = (body as { error?: unknown } | null)?.error
  if (err && typeof err === 'object') {
    const e = err as { code?: string; message?: string; fields?: Record<string, string> }
    return new ApiError(res.status, e.code ?? 'internal', e.message ?? res.statusText, e.fields)
  }
  if (typeof err === 'string') {
    // The CSRF middleware answers {"error": "csrf token missing or mismatched"}.
    return new ApiError(res.status, err.includes('csrf') ? 'csrf' : 'internal', err)
  }
  return new ApiError(res.status, res.status === 401 ? 'unauthenticated' : 'internal', res.statusText)
}

/**
 * Calls the Notulen API with the session cookie. Non-GET requests carry the
 * CSRF header; POSTs carry an Idempotency-Key. Errors become ApiError.
 */
export async function request<T>(method: string, path: string, opts: RequestOptions = {}, retried = false): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  const isForm = typeof FormData !== 'undefined' && opts.body instanceof FormData
  if (opts.body !== undefined && !isForm) headers['Content-Type'] = 'application/json'
  if (method !== 'GET') headers['X-CSRF-Token'] = await getCsrf()
  if (method === 'POST') headers['Idempotency-Key'] = opts.idempotencyKey ?? newIdempotencyKey()

  let res: Response
  try {
    res = await fetch(buildUrl(path, opts.query), {
      method,
      headers,
      credentials: 'include',
      signal: opts.signal,
      body: opts.body === undefined ? undefined : isForm ? (opts.body as FormData) : JSON.stringify(opts.body),
    })
  } catch (e) {
    if ((e as { name?: string }).name === 'AbortError') throw e
    throw new ApiError(0, 'network', 'network error')
  }
  if (!res.ok) {
    const err = await parseError(res)
    if ((err.code === 'csrf' || err.code === 'csrf_failed') && !retried) {
      await getCsrf(true)
      return request<T>(method, path, opts, true)
    }
    throw err
  }
  if (res.status === 204) return undefined as T
  const text = await res.text()
  return (text ? JSON.parse(text) : undefined) as T
}

export const api = {
  get: <T>(path: string, query?: Query, signal?: AbortSignal) => request<T>('GET', path, { query, signal }),
  post: <T>(path: string, body?: unknown, opts: Omit<RequestOptions, 'body'> = {}) => request<T>('POST', path, { ...opts, body: body ?? {} }),
  put: <T>(path: string, body?: unknown) => request<T>('PUT', path, { body: body ?? {} }),
  patch: <T>(path: string, body?: unknown) => request<T>('PATCH', path, { body: body ?? {} }),
  delete: <T>(path: string) => request<T>('DELETE', path),
}

/** Path under a business: biz(id, '/accounts') → /businesses/{id}/accounts. */
export function biz(businessId: string, path = ''): string {
  return `/businesses/${businessId}${path}`
}

/** Reads a JSON column; the API sends jsonb as JSON, older payloads as base64. */
export function decodeJsonBytes<T>(v: string | null | undefined | object): T | null {
  if (v === null || v === undefined || v === '') return null
  if (typeof v === 'object') return v as T
  try {
    const bin = atob(v)
    const bytes = Uint8Array.from(bin, (c) => c.charCodeAt(0))
    return JSON.parse(new TextDecoder().decode(bytes)) as T
  } catch {
    try {
      return JSON.parse(v) as T
    } catch {
      return null
    }
  }
}
