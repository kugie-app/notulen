import { createFileRoute, Link } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { PageContent, PageHeading, TopBar } from '@notulen/ui'
import { StockDocForm } from '../../../../../components/InventoryDocs'
import { InventoryCrumb } from '../../../../../components/InventoryTabs'

export const Route = createFileRoute('/b/$businessId/inventory/transfers/new')({ component: NewDoc })

function NewDoc() {
  const { businessId } = Route.useParams()
  const t = useT()
  return (
    <>
      <TopBar
        title={
          <InventoryCrumb
            businessId={businessId}
            items={[
              <Link key="l" to="/b/$businessId/inventory/transfers" params={{ businessId }} className="hover:text-ink">
                {t('inventory.tab.transfers')}
              </Link>,
              t('inventory.transfers.new'),
            ]}
          />
        }
      />
      <PageContent>
        <PageHeading title={t('inventory.transfers.new')} subtitle={t('inventory.transfers.new.subtitle')} />
        <StockDocForm businessId={businessId} kind="stock-transfers" doc={null} />
      </PageContent>
    </>
  )
}
