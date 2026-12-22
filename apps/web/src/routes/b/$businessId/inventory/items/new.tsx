import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { PageContent, PageHeading, TopBar } from '@notulen/ui'
import { InventoryItemForm } from '../../../../../components/InventoryItemForm'
import { CopySource } from '../../../../../components/CopySource'
import { useItem } from '../../../../../lib/inventory'
import { InventoryCrumb } from '../../../../../components/InventoryTabs'

export const Route = createFileRoute('/b/$businessId/inventory/items/new')({
  validateSearch: (s: Record<string, unknown>): { copy?: string } => ({ copy: typeof s.copy === 'string' && s.copy ? s.copy : undefined }),
  component: NewItem,
})

function NewItem() {
  const { businessId } = Route.useParams()
  const { copy } = Route.useSearch()
  const source = useItem(businessId, copy ?? '', Boolean(copy))
  const t = useT()
  return (
    <>
      <TopBar title={<InventoryCrumb businessId={businessId} items={[t('inventory.item.new')]} />} />
      <PageContent width="form">
        <PageHeading title={t('inventory.item.new')} subtitle={t('inventory.item.new.subtitle')} />
        <CopySource id={copy} query={source}>
          {(doc) => <InventoryItemForm key={copy ?? ''} businessId={businessId} item={null} copyFrom={doc} />}
        </CopySource>
      </PageContent>
    </>
  )
}
