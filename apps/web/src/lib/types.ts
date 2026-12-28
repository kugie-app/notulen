// Shapes of what the Go API returns. Amounts are decimal strings ("1234.50"),
// dates are "YYYY-MM-DD" in requests and RFC 3339 timestamps in responses.

export type Module =
  | 'sales'
  | 'purchases'
  | 'expenses'
  | 'reimbursements'
  | 'bank'
  | 'contacts'
  | 'inventory'
  | 'assets'
  | 'ledger'
  | 'tax'
  | 'reports'
  | 'settings'
  | 'users'
  | 'imports'
  | 'backups'
export type Action = 'view' | 'create' | 'edit' | 'delete'
export type Grants = Partial<Record<Module, Action[]>>
export type Role = 'owner' | 'admin' | 'accountant' | 'staff' | 'viewer' | 'employee'

export interface User {
  id: string
  email: string
  name: string
  locale: 'id' | 'en'
  email_verified: boolean
  is_admin: boolean
}

export interface BusinessSummary {
  id: string
  name: string
  plan: 'free' | 'pro'
  locale: string
  role: Role
  created_at: string
}

export interface Me {
  user: User
  businesses: BusinessSummary[]
}

export interface InvoiceSettings {
  footer_note?: string
  payment_instructions?: string
  terms_days?: number
  show_logo?: boolean
  hide_notulen_branding?: boolean
  [key: string]: unknown
}

export interface BusinessProfile {
  id: string
  name: string
  legal_name: string
  sells: string
  team_size: string
  revenue_band: string
  npwp: string
  nitku: string
  is_pkp: boolean
  pkp_since: string | null
  address: string
  city: string
  phone: string
  email: string
  logo_key: string
  /** Short-lived link to the logo image, when there is one. */
  logo_url?: string
  base_currency: string
  fiscal_year_start: number
  locale: string
  plan: 'free' | 'pro'
  plan_until: string | null
  custom_domain: string
  sender_email: string
  storage_used_bytes: number
  invoice_settings: InvoiceSettings | null
  lock_date: string | null
  created_at: string
  updated_at: string
  role: Role
  grants: Grants
  is_pro: boolean
  storage_limit_bytes: number
}

export type AccountCategory =
  | 'cash_bank'
  | 'receivable'
  | 'inventory'
  | 'other_current_asset'
  | 'fixed_asset'
  | 'depreciation'
  | 'other_asset'
  | 'payable'
  | 'credit_card'
  | 'other_current_liability'
  | 'long_term_liability'
  | 'equity'
  | 'revenue'
  | 'other_income'
  | 'cogs'
  | 'expense'
  | 'other_expense'

export const ACCOUNT_CATEGORIES: AccountCategory[] = [
  'cash_bank',
  'receivable',
  'inventory',
  'other_current_asset',
  'fixed_asset',
  'depreciation',
  'other_asset',
  'payable',
  'credit_card',
  'other_current_liability',
  'long_term_liability',
  'equity',
  'revenue',
  'other_income',
  'cogs',
  'expense',
  'other_expense',
]

/** A row of the synced `accounts` table (Electric) and the base of /accounts. */
export type AccountRow = {
  id: string
  business_id: string
  code: string
  name: string
  name_en: string
  category: AccountCategory
  parent_id: string | null
  is_header: boolean
  description: string
  bank_name: string
  bank_account_number: string
  bank_account_holder: string
  is_archived: boolean
  created_at: string
  updated_at: string
}

/** GET /accounts: an account with its balance in its normal direction. */
export type AccountWithBalance = AccountRow & {
  balance: string
  normal_debit: boolean
  type_code: string
}

/** A row of the synced `journal_entries` table. */
export type JournalEntryRow = {
  id: string
  business_id: string
  number: string
  date: string
  source_type: string
  source_id: string | null
  source_number: string
  memo: string
  reversal_of: string | null
  reversed_by: string | null
  created_by: string | null
  created_at: string
}

export type JournalListRow = JournalEntryRow & { total: string }

export interface JournalLine {
  id: string
  entry_id: string
  line_no: number
  account_id: string
  debit: string
  credit: string
  contact_id: string | null
  description: string
  account_code: string
  account_name: string
  account_name_en: string
}

export interface JournalDetail {
  entry: JournalEntryRow
  lines: JournalLine[]
}

export interface LedgerLine {
  entry_id: string
  number: string
  date: string
  source_type: string
  source_id: string | null
  source_number: string
  memo: string
  description: string
  contact_id: string | null
  debit: string
  credit: string
  balance: string
}

export interface AccountLedger {
  opening: string
  lines: LedgerLine[]
}

/** /account-mappings: the key list has no JSON tags on the server, hence the capitals. */
export interface MappingKey {
  Key: string
  Label: string
  LabelEn: string
  Group: string
}

export interface Mapping {
  key: string
  account_id: string
  used_at: string | null
  code: string
  name: string
  name_en: string
}

export interface MappingsResponse {
  keys: MappingKey[]
  mappings: Mapping[]
}

export interface Member {
  id: string
  user_id: string
  role: Role
  /** JSON Grants override (an object; older servers sent base64 bytes), or null. Read with decodeJsonBytes. */
  permissions: string | null
  /** Days back this member may still record or change transactions; null = no limit. Owners are exempt. */
  backdate_limit_days: number | null
  created_at: string
  email: string
  name: string
}

export interface Invite {
  id: string
  email: string
  role: Role
  expires_at: string
}

export interface PermissionsResponse {
  modules: Module[]
  roles: Record<Role, Grants>
  mine: Grants
}

export interface AuditEntry {
  id: number
  business_id: string
  actor_type: 'user' | 'agent' | 'system' | string
  actor_id: string | null
  actor_name: string
  action: string
  entity: string
  entity_id: string | null
  summary: string
  /** base64 JSON diff, or null */
  changes: string | null
  created_at: string
}

export interface OpeningBalances {
  date: string | null
  entry_id?: string
  lines: JournalLine[]
  /** Customer receivables and supplier payables kept as open invoices and bills. */
  documents?: OpeningDocument[]
}

export interface OpeningDocument {
  kind: 'invoice' | 'bill'
  id: string
  number: string
  date: string
  due_date: string
  account_id: string
  contact_id: string
  contact_name: string
  amount: string
  balance: string
}

export interface YearClose {
  business_id: string
  year_end: string
  entry_id: string | null
  closed_by: string | null
  closed_at: string
}

export interface AdminBusiness {
  id: string
  name: string
  sells: string
  team_size: string
  revenue_band: string
  plan: 'free' | 'pro'
  plan_until: string | null
  created_at: string
  owner_email: string | null
  members: number
  entries: number
  last_activity: string | null
}

export type DocumentTool = 'invoice' | 'kwitansi' | 'surat_jalan' | 'rab' | 'slip_gaji'

/** Someone who used a free document tool on the marketing site. */
export interface ToolLead {
  id: string
  email: string
  company: string
  first_tool: DocumentTool
  tools: DocumentTool[]
  downloads: number
  marketing: boolean
  unsubscribed_at: string | null
  email_refused_at: string | null
  converted_at: string | null
  created_at: string
  last_contact_at: string
}

/** GET /admin/tool-leads: the newest leads and how many match in total. */
export interface ToolLeadList {
  leads: ToolLead[]
  total: number
}

export interface InvitePreview {
  business_name: string
  email: string
  role: Role
}
