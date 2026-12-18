import { ApiError, type Query } from './api'
import { API_URL } from './env'
import { downloadName } from './report'

/** Hands a blob to the browser as a file download. */
export function saveBlob(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

/**
 * Downloads a report file (?format=xlsx|csv|pdf) with the session cookie and
 * saves it. fileName is the fallback name (without extension) for when the
 * Content-Disposition header is not readable cross-origin.
 */
export async function downloadReport(path: string, query: Query, format: 'xlsx' | 'csv' | 'pdf', fileName?: string): Promise<void> {
  const url = new URL(`${API_URL}/api/v1${path}`)
  for (const [k, v] of Object.entries({ ...query, format })) {
    if (v !== undefined && v !== null && String(v) !== '') url.searchParams.set(k, String(v))
  }
  let res: Response
  try {
    res = await fetch(url.toString(), { credentials: 'include' })
  } catch {
    throw new ApiError(0, 'network', 'network error')
  }
  if (!res.ok) {
    let code = res.status === 401 ? 'unauthenticated' : 'internal'
    try {
      const body = (await res.json()) as { error?: { code?: string } }
      code = body.error?.code ?? code
    } catch {
      /* not JSON */
    }
    throw new ApiError(res.status, code, res.statusText)
  }
  saveBlob(await res.blob(), downloadName(res.headers.get('Content-Disposition'), fileName, format))
}
