import { createFileRoute } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { EmptyState, PageContent, PageSpinner, TopBar } from '@notulen/ui'
import { BillForm } from '../../../../../components/purchases/BillForm'
import { usePurchaseDoc, type Bill, type Order, type Receipt } from '../../../../../lib/purchases'

const str = (v: unknown) => (typeof v === 'string' && v !== '' ? v : undefined)

export const Route = createFileRoute('/b/$businessId/purchases/bills/new')({
  validateSearch: (s: Record<string, unknown>): { receipt_id?: string; order_id?: string; supplier_id?: string; copy?: string } => ({
    receipt_id: str(s.receipt_id),
    order_id: str(s.order_id),
    supplier_id: str(s.supplier_id),
    copy: str(s.copy),
  }),
  component: NewBill,
})

function NewBill() {
  const { businessId } = Route.useParams()
  const t = useT()
  const s = Route.useSearch()
  const receipt = usePurchaseDoc<Receipt>(businessId, 'goods-receipts', s.receipt_id)
  const orderId = s.order_id ?? receipt.data?.order_id ?? undefined
  const order = usePurchaseDoc<Order>(businessId, 'purchase-orders', orderId)
  const source = usePurchaseDoc<Bill>(businessId, 'purchase-bills', s.copy)
  const waiting = (s.copy && source.isPending) || (s.receipt_id && receipt.isPending) || (orderId && order.isPending)
  const failed = (s.copy && source.error) || (s.receipt_id && receipt.error) || (orderId && order.error)
  if (waiting || failed) {
    return (
      <>
        <TopBar title={t('purchases.bill.new')} />
        <PageContent>{failed ? <EmptyState title={t('error.title')} description={t('error.loadFailed')} /> : <PageSpinner />}</PageContent>
      </>
    )
  }
  return <BillForm key={`${s.receipt_id ?? ''}${orderId ?? ''}${s.copy ?? ''}${s.supplier_id ?? ''}`} businessId={businessId} copyFrom={source.data} receipt={receipt.data} order={order.data} supplierId={s.supplier_id} />
}
