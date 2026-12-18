import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { DateRangePicker, PageContent, TopBar } from '@notulen/ui'
import { NewDocButton, StockDocList } from '../../../../../components/InventoryDocs'
import { InventoryCrumb, InventoryTabs } from '../../../../../components/InventoryTabs'
import { rangeSearch, withMonthDefault } from '../../../../../lib/dates'
import { can } from '../../../../../lib/grants'
import { useBusiness } from '../../../../../lib/queries'

export const Route = createFileRoute('/b/$businessId/inventory/adjustments/')({ validateSearch: rangeSearch, component: List })

function List() {
  const { businessId } = Route.useParams()
  const { from, to } = withMonthDefault(Route.useSearch())
  const t = useT()
  const navigate = useNavigate({ from: Route.fullPath })
  const grants = useBusiness(businessId).data?.grants
  return (
    <>
      <TopBar
        title={<InventoryCrumb businessId={businessId} items={[t('inventory.tab.adjustments')]} />}
        actions={
          <>
            <DateRangePicker value={{ from, to }} onChange={(r) => void navigate({ search: r })} />
            {can(grants, 'inventory', 'create') && <NewDocButton businessId={businessId} kind="stock-adjustments" />}
          </>
        }
      />
      <PageContent>
        <InventoryTabs businessId={businessId} />
        <StockDocList businessId={businessId} kind="stock-adjustments" from={from} to={to} />
      </PageContent>
    </>
  )
}
