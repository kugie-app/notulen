import type { ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { EmptyState, PageSpinner } from '@notulen/ui'
import { errorMessage } from '../lib/errors'

/** Loads the document a new one is copied from. Without an id the form opens blank. */
export function CopySource<T>({ id, query, children }: { id: string | undefined; query: { data?: T; error: unknown; isPending: boolean }; children: (doc: T | undefined) => ReactNode }) {
  const t = useT()
  if (!id) return children(undefined)
  if (query.data) return children(query.data)
  if (query.isPending) return <PageSpinner />
  return <EmptyState title={t('error.title')} description={errorMessage(query.error, t)} />
}
