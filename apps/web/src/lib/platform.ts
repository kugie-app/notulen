import { useQuery } from '@tanstack/react-query'
import { api, biz } from './api'
import { API_URL } from './env'

// Agents (MCP), service tokens and the email log.

/** The MCP server URL agents connect to. */
export const mcpUrl = () => `${API_URL.replace(/\/+$/, '')}/mcp`

export interface ConnectedAgent {
  id: string
  /** oauth: connected by signing in; service: a personal token */
  kind: 'oauth' | 'service'
  name: string
  client_id?: string | null
  token_hint?: string
  user_id: string
  user_name: string
  user_email: string
  expires_at: string | null
  last_used_at: string | null
  created_at: string
  /** claude, chatgpt, grok or n8n when the API confirmed the app by its return address */
  brand?: string
  /** What the person allowed on the consent screen; null means all access. */
  permissions?: string[] | null
}

/** POST /service-tokens answer: the token is shown once. */
export interface CreatedToken extends ConnectedAgent {
  token: string
  endpoint: string
}

export interface EmailUsage {
  sent_today: number
  daily_cap: number
  resets_at: string
}

export interface EmailLogRow {
  id: string
  kind: string
  entity: string
  entity_id: string | null
  to_addresses: string[] | null
  cc_addresses: string[] | null
  from_address: string
  subject: string
  status: 'queued' | 'sent' | 'failed'
  provider_message_id: string | null
  error: string | null
  created_by: string | null
  created_at: string
  sent_at: string | null
}

export const platformKeys = {
  agents: (id: string) => ['biz', id, 'agents'] as const,
  tokens: (id: string) => ['biz', id, 'agents', 'service-tokens'] as const,
  emailUsage: (id: string) => ['biz', id, 'email', 'usage'] as const,
  emailLog: (id: string, before: string) => ['biz', id, 'email', 'log', before] as const,
}

export const useAgents = (businessId: string) =>
  useQuery({ queryKey: platformKeys.agents(businessId), queryFn: ({ signal }) => api.get<ConnectedAgent[]>(biz(businessId, '/agents'), undefined, signal) })

export const useServiceTokens = (businessId: string) =>
  useQuery({ queryKey: platformKeys.tokens(businessId), queryFn: ({ signal }) => api.get<ConnectedAgent[]>(biz(businessId, '/service-tokens'), undefined, signal) })

export const useEmailUsage = (businessId: string) =>
  useQuery({ queryKey: platformKeys.emailUsage(businessId), queryFn: ({ signal }) => api.get<EmailUsage>(biz(businessId, '/email-usage'), undefined, signal) })

export const EMAIL_PAGE = 50

/** One page of the email log, newest first; before is the created_at of the last row seen. */
export const useEmailLog = (businessId: string, before = '') =>
  useQuery({
    queryKey: platformKeys.emailLog(businessId, before),
    queryFn: ({ signal }) => api.get<EmailLogRow[]>(biz(businessId, '/email-log'), { limit: EMAIL_PAGE, before: before || undefined }, signal),
  })

/** "Budi Santoso" → "BS"; "claude.ai" → "CL". */
export function initials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean)
  if (words.length === 0) return '?'
  if (words.length === 1) return words[0]!.slice(0, 2).toUpperCase()
  return (words[0]![0]! + words[1]![0]!).toUpperCase()
}

/** Share of the daily cap used, clamped to 0–100. */
export function usagePercent(u: Pick<EmailUsage, 'sent_today' | 'daily_cap'>): number {
  if (u.daily_cap <= 0) return 100
  return Math.min(100, Math.max(0, Math.round((u.sent_today / u.daily_cap) * 100)))
}
