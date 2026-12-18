import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { EmptyState, PageContent, PageSpinner, TopBar } from '@notulen/ui'
import { BillForm } from '../../../../../components/purchases/BillForm'
import { usePurchaseDoc, type Bill } from '../../../../../lib/purchases'

export const Route = createFileRoute('/b/$businessId/purchases/bills/$billId_/edit')({ component: EditBill })

function EditBill() {
  const { businessId, billId } = Route.useParams()
  const t = useT()
  const bill = usePurchaseDoc<Bill>(businessId, 'purchase-bills', billId)
  if (!bill.data) {
    return (
      <>
        <TopBar title={t('nav.purchases.bills')} />
        <PageContent>{bill.error ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  return <BillForm key={bill.data.id} businessId={businessId} bill={bill.data} />
}
