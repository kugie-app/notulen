import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import type { SelectOption } from '@notulen/ui'
import { api, biz } from './api'
import type { LedgerLine } from './types'

// Contacts (PRO-1993): one list for customers, suppliers and employees.

export type TaxIdType = 'NPWP' | 'NIK' | 'PASSPORT' | 'OTHER'
export type ContactKindFilter = 'all' | 'customer' | 'supplier' | 'employee'

/** A contact as GET /contacts and GET /contacts/{id} return it. */
export interface Contact {
  id: string
  business_id: string
  code: string
  name: string
  company: string
  is_customer: boolean
  is_supplier: boolean
  is_employee: boolean
  is_foreign: boolean
  emails: string[] | null
  phones: string[] | null
  billing_address: string
  billing_city: string
  billing_postal_code: string
  shipping_address: string
  shipping_city: string
  shipping_postal_code: string
  tax_id_type: TaxIdType
  tax_id_number: string
  taxpayer_name: string
  nitku: string
  nppkp: string
  is_pkp: boolean
  country_code: string
  tax_address_same: boolean
  tax_address: string
  prices_include_tax: boolean
  sales_transaction_type: string
  sales_transaction_code: string
  purchase_transaction_type: string
  purchase_transaction_code: string
  payment_terms_days: number
  credit_limit: string
  ar_account_id: string | null
  ap_account_id: string | null
  notes: string
  is_archived: boolean
  /** Supplier: bills can't be saved without the supplier's invoice number */
  requires_invoice_number: boolean
  created_at: string
  updated_at: string
}

/** Body of POST and PUT /contacts. */
export type ContactInput = Omit<Contact, 'id' | 'business_id' | 'created_at' | 'updated_at' | 'emails' | 'phones'> & {
  emails: string[]
  phones: string[]
}

export interface ContactBalance {
  receivable: string
  payable: string
  net: string
}

export interface ContactLedgerLine extends LedgerLine {
  account_code: string
  account_name: string
  account_category: string
}

export interface ContactLedger {
  opening: string
  closing: string
  lines: ContactLedgerLine[]
}

export const contactKeys = {
  all: (id: string) => ['biz', id, 'contacts'] as const,
  list: (id: string, filter: { type?: string; q?: string; archived?: boolean }) => ['biz', id, 'contacts', 'list', filter] as const,
  one: (id: string, contactId: string) => ['biz', id, 'contacts', 'one', contactId] as const,
  // Balances and ledgers come from journal lines: under 'ledger' so a synced journal entry refreshes them.
  balance: (id: string, contactId: string) => ['biz', id, 'ledger', 'contact-balance', contactId] as const,
  ledger: (id: string, contactId: string, from: string, to: string) => ['biz', id, 'ledger', 'contact-ledger', contactId, from, to] as const,
}

export const useContacts = (businessId: string, filter: { type?: ContactKindFilter; q?: string; archived?: boolean } = {}, enabled = true) =>
  useQuery({
    queryKey: contactKeys.list(businessId, { type: filter.type === 'all' ? undefined : filter.type, q: filter.q?.trim() || undefined, archived: filter.archived }),
    queryFn: ({ signal }) =>
      api.get<Contact[]>(
        biz(businessId, '/contacts'),
        { type: filter.type === 'all' ? undefined : filter.type, q: filter.q?.trim() || undefined, archived: filter.archived ? 'true' : undefined, limit: 1000 },
        signal,
      ),
    enabled,
    placeholderData: (prev) => prev,
  })

/** A row of GET /contacts: the contact with its open balances and last journal activity. */
export interface ContactListRow extends Contact {
  receivable: string
  payable: string
  last_activity_at: string | null
}

/** Active contacts per type (and archived ones), from GET /contacts?with_counts=1. */
export interface ContactCounts {
  all: number
  customers: number
  suppliers: number
  employees: number
  archived: number
}

/** The contact list screen: rows with balances plus type counts for the tabs. */
export const useContactList = (businessId: string, filter: { q?: string; archived?: boolean }) =>
  useQuery({
    queryKey: [...contactKeys.list(businessId, { q: filter.q?.trim() || undefined, archived: filter.archived }), 'counts'] as const,
    queryFn: ({ signal }) =>
      api.get<{ rows: ContactListRow[]; counts: ContactCounts }>(
        biz(businessId, '/contacts'),
        { q: filter.q?.trim() || undefined, archived: filter.archived ? 'true' : undefined, limit: 1000, with_counts: 1 },
        signal,
      ),
    placeholderData: (prev) => prev,
  })

/**
 * Tab counts for the contact list. The server counts active contacts per
 * type; "both" (and any count with the foreign-only or archived filter on)
 * is counted from the loaded rows.
 */
export function contactTabCounts(
  rows: Array<Pick<Contact, 'is_customer' | 'is_supplier' | 'is_employee' | 'is_foreign'>>,
  server: ContactCounts | undefined,
  opts: { foreignOnly: boolean; archived: boolean },
): Record<ContactTab, number> {
  const list = rows.filter((c) => !opts.foreignOnly || c.is_foreign)
  const local = (k: ContactTab) => list.filter((c) => matchesTab(c, k)).length
  if (!server || opts.foreignOnly || opts.archived) {
    return { all: local('all'), customer: local('customer'), supplier: local('supplier'), both: local('both'), employee: local('employee') }
  }
  return { all: server.all, customer: server.customers, supplier: server.suppliers, both: local('both'), employee: server.employees }
}

export const useContact = (businessId: string, contactId: string) =>
  useQuery({ queryKey: contactKeys.one(businessId, contactId), queryFn: ({ signal }) => api.get<Contact>(biz(businessId, `/contacts/${contactId}`), undefined, signal) })

export const useContactBalance = (businessId: string, contactId: string) =>
  useQuery({ queryKey: contactKeys.balance(businessId, contactId), queryFn: ({ signal }) => api.get<ContactBalance>(biz(businessId, `/contacts/${contactId}/balance`), undefined, signal) })

export const useContactLedger = (businessId: string, contactId: string, from: string, to: string) =>
  useQuery({
    queryKey: contactKeys.ledger(businessId, contactId, from, to),
    queryFn: ({ signal }) => api.get<ContactLedger>(biz(businessId, `/contacts/${contactId}/ledger`), { from, to }, signal),
  })

/** Picker options for contacts (active only), optionally only customers or suppliers. */
export function useContactOptions(businessId: string, kind: ContactKindFilter = 'all', enabled = true): { options: SelectOption[]; byId: Map<string, Contact>; isPending: boolean } {
  const q = useContacts(businessId, { type: kind }, enabled)
  return useMemo(() => {
    const rows = q.data ?? []
    return {
      options: rows.map((c) => ({ value: c.id, label: c.name, hint: c.code })),
      byId: new Map(rows.map((c) => [c.id, c])),
      isPending: q.isPending,
    }
  }, [q.data, q.isPending])
}

const nonDigits = /\D/g

/**
 * The NITKU the server fills in when the field is left empty: a 16-digit
 * NPWP or NIK (a 15-digit NPWP gets a leading 0) followed by 000000 (the
 * head office). Returns "" when the number is not a valid NPWP/NIK.
 */
export function defaultNitku(type: TaxIdType, number: string): string {
  if (type !== 'NPWP' && type !== 'NIK') return ''
  let d = number.replace(nonDigits, '')
  if (type === 'NPWP' && d.length === 15) d = '0' + d
  return d.length === 16 ? d + '000000' : ''
}

/** "0912441033812000" → "0912 4410 3381 2000" for reading; other lengths are left as they are. */
export function formatTaxNumber(n: string): string {
  const d = n.replace(nonDigits, '')
  if (d.length !== 16 && d.length !== 22) return n
  return d.replace(/(\d{4})(?=\d)/g, '$1 ')
}

/** The ContactRow tag for a contact. */
export function contactKind(c: Pick<Contact, 'is_customer' | 'is_supplier' | 'is_employee' | 'is_foreign'>): 'client' | 'supplier' | 'both' | 'foreign' | 'employee' {
  if (c.is_foreign) return 'foreign'
  if (c.is_customer && c.is_supplier) return 'both'
  if (c.is_supplier) return 'supplier'
  if (c.is_customer) return 'client'
  if (c.is_employee) return 'employee'
  return 'client'
}

/** Client-side filter for the contact list tabs. "both" = customer and supplier. */
export type ContactTab = 'all' | 'customer' | 'supplier' | 'both' | 'employee'

export function matchesTab(c: Pick<Contact, 'is_customer' | 'is_supplier' | 'is_employee'>, tab: ContactTab): boolean {
  switch (tab) {
    case 'all':
      return true
    case 'customer':
      return c.is_customer
    case 'supplier':
      return c.is_supplier
    case 'both':
      return c.is_customer && c.is_supplier
    case 'employee':
      return c.is_employee
  }
}

/** A blank contact form. kind preselects the type. */
export function emptyContact(kind: ContactTab = 'customer'): ContactInput {
  return {
    code: '',
    name: '',
    company: '',
    is_customer: kind === 'customer' || kind === 'both' || kind === 'all',
    is_supplier: kind === 'supplier' || kind === 'both',
    is_employee: kind === 'employee',
    is_foreign: false,
    emails: [],
    phones: [],
    billing_address: '',
    billing_city: '',
    billing_postal_code: '',
    shipping_address: '',
    shipping_city: '',
    shipping_postal_code: '',
    tax_id_type: 'NPWP',
    tax_id_number: '',
    taxpayer_name: '',
    nitku: '',
    nppkp: '',
    is_pkp: false,
    country_code: 'IDN',
    tax_address_same: true,
    tax_address: '',
    prices_include_tax: false,
    sales_transaction_type: 'CTAS_INVOICE',
    sales_transaction_code: '04',
    purchase_transaction_type: 'CTAS_INVOICE',
    purchase_transaction_code: '04',
    payment_terms_days: 0,
    credit_limit: '0',
    ar_account_id: null,
    ap_account_id: null,
    notes: '',
    is_archived: false,
    requires_invoice_number: false,
  }
}

/** The editable part of a stored contact, for PUT. */
export function contactToInput(c: Contact): ContactInput {
  // A list row also carries balances, which PUT refuses as unknown fields.
  const { id: _id, business_id: _b, created_at: _c, updated_at: _u, receivable: _r, payable: _p, last_activity_at: _l, emails, phones, ...rest } = c as Contact & Partial<ContactListRow>
  return { ...rest, emails: emails ?? [], phones: phones ?? [] }
}

/** The line under a contact's name: its tax id, or the country for a foreign contact without one. */
export function taxIdLine(c: Pick<Contact, 'tax_id_type' | 'tax_id_number' | 'is_foreign' | 'country_code'>): string {
  if (c.tax_id_number) return `${c.tax_id_type === 'OTHER' ? '' : c.tax_id_type + ' '}${formatTaxNumber(c.tax_id_number)}`
  if (c.is_foreign) return c.country_code
  return ''
}
