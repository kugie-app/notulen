// The public invoice page (/i/<token>): GET /api/v1/public/invoices/{token}.
// No session; a 404 means unknown, void or draft, a 410 invoice_paid means paid.

export interface PublicInvoice {
  business: { name: string; legal_name: string; address: string; city: string; npwp: string; phone: string; email: string; logo_url?: string }
  invoice: {
    number: string
    date: string
    due_date: string
    status: string
    customer_name: string
    customer_address: string
    reference: string
    notes: string
    terms: string
    prices_include_tax: boolean
    transaction_code: string
    faktur_number: string
    lines: PublicLine[]
    subtotal: string
    discount: string
    dpp: string
    other_dpp: string
    ppn: string
    ppnbm: string
    total: string
    paid_amount: string
    balance: string
  }
  payment: { bank_accounts: Array<{ bank_name: string; account_number: string; account_holder: string }> | null; note: string }
  claim_pending: boolean
  powered_by: boolean
}

export interface PublicLine {
  description: string
  qty: string
  unit: string
  unit_price: string
  discount: string
  /** Before tax and the document discount (newer APIs). */
  subtotal?: string
  dpp: string
  other_dpp?: string
  ppn: string
  total: string
}

/**
 * The amount shown on a line: what the customer typed prices in. With tax
 * included that is the line total; otherwise the pre-tax line amount, so the
 * lines add up to the subtotal before the document discount (older APIs
 * without subtotal fall back to the DPP).
 */
export function publicLineAmount(l: PublicLine, pricesIncludeTax: boolean): string {
  if (pricesIncludeTax) return l.total
  return l.subtotal ?? l.dpp
}

export class PublicError extends Error {
  constructor(
    public status: number,
    public code: string,
    public fields: Record<string, string> = {},
  ) {
    super(code)
  }
}

/**
 * What the page shows: the payment instructions (open), "Menunggu bank"
 * after the customer says they paid (claimed), or "Lunas" (paid).
 */
export function publicStatus(d: Pick<PublicInvoice, 'invoice' | 'claim_pending'>, justClaimed: boolean): 'open' | 'claimed' | 'paid' {
  if (d.invoice.status === 'paid') return 'paid'
  if (justClaimed || d.claim_pending || d.invoice.status === 'awaiting_bank') return 'claimed'
  return 'open'
}
