// Emailed links are single use. React StrictMode and re-renders can run an
// effect twice, so each token is consumed at most once per page load.
const inflight = new Map<string, Promise<unknown>>()

export function consumeOnce<T>(key: string, fn: () => Promise<T>): Promise<T> {
  let p = inflight.get(key) as Promise<T> | undefined
  if (!p) {
    p = fn()
    inflight.set(key, p)
  }
  return p
}
