import { keepPreviousData, queryOptions, useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { api, biz, type Query } from './api'
import type {
  AccountLedger,
  AccountWithBalance,
  AdminBusiness,
  AuditEntry,
  BusinessProfile,
  Invite,
  JournalDetail,
  JournalListRow,
  MappingsResponse,
  Me,
  Member,
  OpeningBalances,
  PermissionsResponse,
  ToolLeadList,
  YearClose,
} from './types'

/**
 * Query keys. Everything for one business lives under ['biz', id] so
 * switching business or signing out can drop it in one call.
 * Ledger data is under ['biz', id, 'ledger'] and is invalidated whenever a
 * journal entry syncs in (see useLedgerSyncInvalidation).
 */
export const qk = {
  me: ['me'] as const,
  business: (id: string) => ['biz', id] as const,
  bizScope: (id: string, scope: string) => ['biz', id, scope] as const,
  accounts: (id: string, asOf?: string) => ['biz', id, 'ledger', 'accounts', asOf ?? 'now'] as const,
  accountLedger: (id: string, accountId: string, from: string, to: string) => ['biz', id, 'ledger', 'account-ledger', accountId, from, to] as const,
  journals: (id: string, from: string, to: string) => ['biz', id, 'ledger', 'journals', from, to] as const,
  journal: (id: string, entryId: string) => ['biz', id, 'ledger', 'journal', entryId] as const,
  opening: (id: string) => ['biz', id, 'ledger', 'opening'] as const,
  yearCloses: (id: string) => ['biz', id, 'ledger', 'year-close'] as const,
  mappings: (id: string) => ['biz', id, 'ledger', 'mappings'] as const,
  members: (id: string) => ['biz', id, 'members'] as const,
  invites: (id: string) => ['biz', id, 'invites'] as const,
  permissions: (id: string) => ['biz', id, 'permissions'] as const,
  audit: (id: string, filter: string) => ['biz', id, 'audit', filter] as const,
  admin: ['admin', 'businesses'] as const,
  adminLeads: ['admin', 'tool-leads'] as const,
}

export const meQuery = queryOptions({
  queryKey: qk.me,
  queryFn: ({ signal }) => api.get<Me>('/auth/me', undefined, signal),
  staleTime: 60_000,
  retry: false,
})

export const businessQuery = (id: string) =>
  queryOptions({
    queryKey: qk.business(id),
    queryFn: ({ signal }) => api.get<BusinessProfile>(biz(id, '/'), undefined, signal),
    staleTime: 60_000,
    retry: false,
  })

export const useMe = () => useQuery(meQuery)
export const useBusiness = (id: string) => useQuery(businessQuery(id))

export const useAccounts = (id: string, asOf?: string) =>
  useQuery({ queryKey: qk.accounts(id, asOf), queryFn: ({ signal }) => api.get<AccountWithBalance[]>(biz(id, '/accounts'), { as_of: asOf }, signal) })

export const useAccountLedger = (id: string, accountId: string, from: string, to: string) =>
  useQuery({
    queryKey: qk.accountLedger(id, accountId, from, to),
    queryFn: ({ signal }) => api.get<AccountLedger>(biz(id, `/accounts/${accountId}/ledger`), { from, to }, signal),
  })

export const useJournals = (id: string, from: string, to: string) =>
  useQuery({ queryKey: qk.journals(id, from, to), queryFn: ({ signal }) => api.get<JournalListRow[]>(biz(id, '/journals'), { from, to, limit: 500 }, signal) })

export const useJournal = (id: string, entryId: string) =>
  useQuery({ queryKey: qk.journal(id, entryId), queryFn: ({ signal }) => api.get<JournalDetail>(biz(id, `/journals/${entryId}`), undefined, signal) })

export const useOpeningBalances = (id: string) =>
  useQuery({ queryKey: qk.opening(id), queryFn: ({ signal }) => api.get<OpeningBalances>(biz(id, '/opening-balances'), undefined, signal) })

export const useYearCloses = (id: string) =>
  useQuery({ queryKey: qk.yearCloses(id), queryFn: ({ signal }) => api.get<YearClose[]>(biz(id, '/year-close'), undefined, signal) })

export const useMappings = (id: string) =>
  useQuery({ queryKey: qk.mappings(id), queryFn: ({ signal }) => api.get<MappingsResponse>(biz(id, '/account-mappings'), undefined, signal) })

export const useMembers = (id: string, enabled = true) =>
  useQuery({ queryKey: qk.members(id), queryFn: ({ signal }) => api.get<Member[]>(biz(id, '/members'), undefined, signal), enabled })

export const useInvites = (id: string, enabled = true) =>
  useQuery({ queryKey: qk.invites(id), queryFn: ({ signal }) => api.get<Invite[]>(biz(id, '/invites'), undefined, signal), enabled })

export const usePermissions = (id: string) =>
  useQuery({ queryKey: qk.permissions(id), queryFn: ({ signal }) => api.get<PermissionsResponse>(biz(id, '/permissions'), undefined, signal), staleTime: 5 * 60_000 })

/** Audit log, newest first, 100 per page; next pages via ?before=<last id>. */
export const useAudit = (id: string, filter: { actor_type?: string; entity?: string }) =>
  useInfiniteQuery({
    queryKey: qk.audit(id, JSON.stringify(filter)),
    initialPageParam: undefined as number | undefined,
    queryFn: ({ signal, pageParam }) => api.get<AuditEntry[]>(biz(id, '/audit'), { ...filter, before: pageParam }, signal),
    getNextPageParam: (last) => (last.length === 100 ? last[last.length - 1]!.id : undefined),
  })

export const useAdminLeads = (filters: Query) =>
  useQuery({
    queryKey: [...qk.adminLeads, filters],
    queryFn: ({ signal }) => api.get<ToolLeadList>('/admin/tool-leads', filters, signal),
    placeholderData: keepPreviousData,
  })
export const useAdminBusinesses = (enabled: boolean) =>
  useQuery({ queryKey: qk.admin, queryFn: ({ signal }) => api.get<AdminBusiness[]>('/admin/businesses', undefined, signal), enabled })
