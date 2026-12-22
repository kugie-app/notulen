import { isApiError } from './api'

/** Errors that every following item would get too. */
const STOP = new Set(['email_limit_reached', 'storage_unavailable', 'forbidden', 'unauthorized'])

export interface BulkResult<T> {
  done: T[]
  failed: Array<{ item: T; error: unknown }>
  /** Not tried, because an earlier error applies to all */
  skipped: T[]
}

/** Runs one request after the other. A failure does not stop the rest, unless the rest would fail the same way. */
export async function runEach<T>(items: T[], run: (item: T) => Promise<unknown>, onProgress?: (n: number) => void): Promise<BulkResult<T>> {
  const out: BulkResult<T> = { done: [], failed: [], skipped: [] }
  for (const [i, item] of items.entries()) {
    onProgress?.(i + 1)
    try {
      await run(item)
      out.done.push(item)
    } catch (error) {
      out.failed.push({ item, error })
      if (isApiError(error) && (STOP.has(error.code) || error.status === 0)) {
        out.skipped = items.slice(i + 1)
        break
      }
    }
  }
  return out
}

/** The contact all rows share, or null. */
export function sameContact<T>(rows: T[], contact: (r: T) => string): string | null {
  const first = rows[0]
  return first && rows.every((r) => contact(r) === contact(first)) ? contact(first) : null
}

/** Ids in a search param: "a,b". */
export const splitIds = (v: string | undefined): string[] => (v ? v.split(',').filter(Boolean) : [])
