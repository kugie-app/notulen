import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { PageContent, TopBar } from '@notulen/ui'
import { MasterList, NegativeStockToggle } from '../../../../components/InventorySettings'
import { InventoryCrumb, InventoryTabs } from '../../../../components/InventoryTabs'

export const Route = createFileRoute('/b/$businessId/inventory/settings')({ component: InventorySettings })

function InventorySettings() {
  const { businessId } = Route.useParams()
  const t = useT()
  return (
    <>
      <TopBar title={<InventoryCrumb businessId={businessId} items={[t('inventory.tab.settings')]} />} />
      <PageContent>
        <InventoryTabs businessId={businessId} />
        <div className="flex max-w-[960px] flex-col gap-6">
          <NegativeStockToggle businessId={businessId} />
          <MasterList businessId={businessId} kind="warehouses" />
          <MasterList businessId={businessId} kind="units" />
          <MasterList businessId={businessId} kind="categories" />
        </div>
      </PageContent>
    </>
  )
}
