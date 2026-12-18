import { createFileRoute, Link } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { PageContent, PageHeading, TopBar } from '@notulen/ui'
import { StockDocForm } from '../../../../../components/InventoryDocs'
import { InventoryCrumb } from '../../../../../components/InventoryTabs'

export const Route = createFileRoute('/b/$businessId/inventory/counts/new')({ component: NewDoc })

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
              <Link key="l" to="/b/$businessId/inventory/counts" params={{ businessId }} className="hover:text-ink">
                {t('inventory.tab.counts')}
              </Link>,
              t('inventory.counts.new'),
            ]}
          />
        }
      />
      <PageContent>
        <PageHeading title={t('inventory.counts.new')} subtitle={t('inventory.counts.new.subtitle')} />
        <StockDocForm businessId={businessId} kind="stock-counts" doc={null} />
      </PageContent>
    </>
  )
}
