import { Menu, MenuButton, MenuItem, MenuItems } from '@headlessui/react'
import { useNavigate } from '@tanstack/react-router'
import { useT, type MessageKey } from '@notulen/i18n'
import { Button } from '@notulen/ui'
import type { Contact } from '../lib/contacts'
import { can } from '../lib/grants'
import { useBusiness } from '../lib/queries'

interface Entry {
  label: MessageKey
  go: () => unknown
}

/** "Create" on a contact's page: a new document with this customer or supplier already filled in. */
export function ContactCreateMenu({ businessId, contact }: { businessId: string; contact: Contact }) {
  const t = useT()
  const navigate = useNavigate()
  const grants = useBusiness(businessId).data?.grants
  const params = { businessId }
  const customer = { contact_id: contact.id }
  const supplier = { supplier_id: contact.id }
  const groups: Entry[][] = []
  if (contact.is_customer && can(grants, 'sales', 'create')) {
    groups.push([
      { label: 'palette.new.invoice', go: () => navigate({ to: '/b/$businessId/sales/invoices/new', params, search: customer }) },
      { label: 'palette.new.salesPayment', go: () => navigate({ to: '/b/$businessId/sales/payments/new', params, search: customer }) },
      { label: 'palette.new.quote', go: () => navigate({ to: '/b/$businessId/sales/quotes/new', params, search: customer }) },
      { label: 'palette.new.salesOrder', go: () => navigate({ to: '/b/$businessId/sales/orders/new', params, search: customer }) },
      { label: 'palette.new.delivery', go: () => navigate({ to: '/b/$businessId/sales/deliveries/new', params, search: customer }) },
      { label: 'palette.new.salesDeposit', go: () => navigate({ to: '/b/$businessId/sales/deposits/new', params, search: customer }) },
    ])
  }
  if (contact.is_supplier && can(grants, 'purchases', 'create')) {
    groups.push([
      { label: 'palette.new.bill', go: () => navigate({ to: '/b/$businessId/purchases/bills/new', params, search: supplier }) },
      { label: 'palette.new.billPayment', go: () => navigate({ to: '/b/$businessId/purchases/payments/new', params, search: supplier }) },
      { label: 'palette.new.purchaseOrder', go: () => navigate({ to: '/b/$businessId/purchases/orders/new', params, search: supplier }) },
      { label: 'palette.new.purchaseDeposit', go: () => navigate({ to: '/b/$businessId/purchases/deposits/new', params, search: supplier }) },
    ])
  }
  if (contact.is_supplier && can(grants, 'expenses', 'create')) {
    groups.push([{ label: 'palette.new.expense', go: () => navigate({ to: '/b/$businessId/expenses/new', params, search: customer }) }])
  }
  if (contact.is_archived || groups.length === 0) return null
  return (
    <Menu>
      <MenuButton as={Button} size="sm" label={t('form.create')} />
      <MenuItems anchor="bottom end" className="z-50 flex w-60 flex-col rounded-[10px] border border-border bg-surface p-1.5 font-sans shadow-[var(--shadow-pop)] outline-none [--anchor-gap:4px]">
        {groups.map((g, i) => (
          <div key={i} className={i > 0 ? 'mt-1.5 flex flex-col border-t border-border pt-1.5' : 'flex flex-col'}>
            {g.map((e) => (
              <MenuItem key={e.label}>
                <button type="button" onClick={() => void e.go()} className="rounded-[6px] px-2.5 py-2 text-left text-[13px] text-ink data-[focus]:bg-raised">
                  {t(e.label)}
                </button>
              </MenuItem>
            ))}
          </div>
        ))}
      </MenuItems>
    </Menu>
  )
}
