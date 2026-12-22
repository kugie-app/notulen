import { useEffect, useRef, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useT } from '@notulen/i18n'
import { Breadcrumb, DateInput, PageContent, Select, Textarea, TextField, TopBar } from '@notulen/ui'
import { SalesLinesEditor } from '../../../../../components/SalesLines'
import { api, biz } from '../../../../../lib/api'
import { today } from '../../../../../lib/dates'
import { useWarehouseOptions } from '../../../../../lib/inventory'
import { useSave } from '../../../../../lib/mutation'
import { useUnsaved } from '../../../../../lib/unsaved'
import { useCustomerOptions } from '../../../../../components/SalesShared'
import { linesForApi, newLine, salesKeys, type Delivery, type EditorLine } from '../../../../../lib/sales'
import type { Contact } from '../../../../../lib/contacts'
import { ContactPicker } from '../../../../../components/create/ContactPicker'
import { SaveButton } from '../../../../../components/SaveButton'

export const Route = createFileRoute('/b/$businessId/sales/deliveries/new')({
  validateSearch: (s: Record<string, unknown>): { contact_id?: string } => ({ contact_id: typeof s.contact_id === 'string' && s.contact_id ? s.contact_id : undefined }),
  component: NewDelivery,
})

/** A delivery without an order. Deliveries from an order start on the order screen. */
function NewDelivery() {
  const { businessId } = Route.useParams()
  const t = useT()
  const navigate = useNavigate()
  const warehouses = useWarehouseOptions(businessId)
  const given = Route.useSearch().contact_id
  const [contactId, setContactId] = useState<string | null>(given ?? null)
  const [date, setDate] = useState(today())
  const [warehouseId, setWarehouseId] = useState<string | null>(null)
  const [reference, setReference] = useState('')
  const [notes, setNotes] = useState('')
  const [address, setAddress] = useState('')
  const [carrier, setCarrier] = useState('')
  const [tracking, setTracking] = useState('')
  const [lines, setLines] = useState<EditorLine[]>([newLine()])
  const unsaved = useUnsaved([contactId, date, warehouseId, reference, notes, address, carrier, tracking, lines])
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
    onSuccess: (d) => {
      unsaved.markSaved()
      void navigate({ to: '/b/$businessId/sales/deliveries/$deliveryId', params: { businessId, deliveryId: d.id } })
    },
  })
  const fe = save.fieldErrors
  const pickCustomer = (id: string | null, c?: Contact) => {
    setContactId(id)
    if (c && !address) setAddress([c.shipping_address || c.billing_address, c.shipping_city || c.billing_city].filter(Boolean).join(', '))
  }
  // A customer given by the page we came from fills the address like one picked by hand.
  const prefill = useRef(given)
  const customer = useCustomerOptions(businessId).byId.get(given ?? '')
  useEffect(() => {
    if (!customer || !prefill.current) return
    prefill.current = undefined
    if (contactId === customer.id) pickCustomer(customer.id, customer)
  })
  return (
    <>
      {unsaved.dialog}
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
        actions={<SaveButton size="sm" label={t('common.save')} loading={save.isPending} onClick={() => save.mutate()} />}
      />
      <PageContent>
        <div className="grid grid-cols-3 gap-4 max-[900px]:grid-cols-1">
          <ContactPicker businessId={businessId} kind="customer" label={t('sales.field.customer')} value={contactId} onChange={pickCustomer} error={fe.contact_id} />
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
