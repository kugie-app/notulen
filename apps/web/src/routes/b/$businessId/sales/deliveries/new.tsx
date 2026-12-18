import { useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { Breadcrumb, Button, Combobox, DateInput, PageContent, Select, Textarea, TextField, TopBar } from '@notulen/ui'
import { SalesLinesEditor } from '../../../../../components/SalesLines'
import { useCustomerOptions } from '../../../../../components/SalesShared'
import { api, biz } from '../../../../../lib/api'
import { today } from '../../../../../lib/dates'
import { useWarehouseOptions } from '../../../../../lib/inventory'
import { useSave } from '../../../../../lib/mutation'
import { linesForApi, newLine, salesKeys, type Delivery, type EditorLine } from '../../../../../lib/sales'

export const Route = createFileRoute('/b/$businessId/sales/deliveries/new')({ component: NewDelivery })

/** A delivery without an order. Deliveries from an order start on the order screen. */
function NewDelivery() {
  const { businessId } = Route.useParams()
  const t = useT()
  const navigate = useNavigate()
  const customers = useCustomerOptions(businessId)
  const warehouses = useWarehouseOptions(businessId)
  const [contactId, setContactId] = useState<string | null>(null)
  const [date, setDate] = useState(today())
  const [warehouseId, setWarehouseId] = useState<string | null>(null)
  const [reference, setReference] = useState('')
  const [notes, setNotes] = useState('')
  const [address, setAddress] = useState('')
  const [carrier, setCarrier] = useState('')
  const [tracking, setTracking] = useState('')
  const [lines, setLines] = useState<EditorLine[]>([newLine()])
  const save = useSave({
    mutationFn: (_: void, ctx) =>
      api.post<Delivery>(
        biz(businessId, '/sales/deliveries'),
        {
          contact_id: contactId,
          date,
          warehouse_id: warehouseId ?? warehouses.defaultId,
          reference,
          notes,
          shipping_address: address,
          carrier,
          tracking_number: tracking,
          lines: linesForApi(lines).map((l) => ({ item_id: l.item_id, description: l.description, qty: l.qty, unit_id: l.unit_id, warehouse_id: l.warehouse_id })),
        },
        ctx,
      ),
    invalidate: () => [salesKeys.all(businessId), ['biz', businessId, 'inventory'], ['biz', businessId, 'ledger']],
    success: 'sales.delivery.created',
    onSuccess: (d) => void navigate({ to: '/b/$businessId/sales/deliveries/$deliveryId', params: { businessId, deliveryId: d.id } }),
  })
  const fe = save.fieldErrors
  const pickCustomer = (id: string | null) => {
    setContactId(id)
    const c = id ? customers.byId.get(id) : undefined
    if (c && !address) setAddress([c.shipping_address || c.billing_address, c.shipping_city || c.billing_city].filter(Boolean).join(', '))
  }
  return (
    <>
      <TopBar
        title={
          <Breadcrumb
            items={[
              <Link key="l" to="/b/$businessId/sales/deliveries" params={{ businessId }} className="hover:text-ink">
                {t('sales.deliveries')}
              </Link>,
              t('sales.delivery.new'),
            ]}
          />
        }
        actions={<Button size="sm" label={t('common.save')} loading={save.isPending} onClick={() => save.mutate()} />}
      />
      <PageContent>
        <div className="grid grid-cols-3 gap-4 max-[900px]:grid-cols-1">
          <Combobox label={t('sales.field.customer')} value={contactId} options={customers.options} onChange={pickCustomer} error={fe.contact_id} />
          <DateInput label={t('sales.field.date')} value={date} onChange={setDate} error={fe.date} />
          <Select label={t('sales.field.warehouse')} value={warehouseId ?? warehouses.defaultId} options={warehouses.options} onChange={setWarehouseId} error={fe.warehouse_id} />
        </div>
        <SalesLinesEditor businessId={businessId} lines={lines} onChange={setLines} priced={false} errors={fe} />
        <div className="grid grid-cols-2 gap-4 max-[900px]:grid-cols-1">
          <Textarea label={t('sales.field.shippingAddress')} value={address} rows={3} onChange={(e) => setAddress(e.target.value)} />
          <div className="flex flex-col gap-4">
            <TextField label={t('sales.field.carrier')} value={carrier} onChange={(e) => setCarrier(e.target.value)} />
            <TextField label={t('sales.field.tracking')} value={tracking} onChange={(e) => setTracking(e.target.value)} />
          </div>
          <TextField label={t('sales.field.reference')} value={reference} onChange={(e) => setReference(e.target.value)} />
          <Textarea label={t('sales.field.notes')} value={notes} rows={2} onChange={(e) => setNotes(e.target.value)} />
        </div>
      </PageContent>
    </>
  )
}
