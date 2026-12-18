import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { PageContent, PageHeading, TopBar } from '@notulen/ui'
import { InventoryItemForm } from '../../../../../components/InventoryItemForm'
import { InventoryCrumb } from '../../../../../components/InventoryTabs'

export const Route = createFileRoute('/b/$businessId/inventory/items/new')({ component: NewItem })

function NewItem() {
  const { businessId } = Route.useParams()
  const t = useT()
  return (
    <>
      <TopBar title={<InventoryCrumb businessId={businessId} items={[t('inventory.item.new')]} />} />
      <PageContent width="form">
        <PageHeading title={t('inventory.item.new')} subtitle={t('inventory.item.new.subtitle')} />
        <InventoryItemForm businessId={businessId} item={null} />
      </PageContent>
    </>
  )
}
