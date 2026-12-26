import type { Action, Grants, Module } from './types'

/** Whether grants allow action on module. A missing module means no access. */
export function can(grants: Grants | undefined, module: Module, action: Action = 'view'): boolean {
  return Boolean(grants?.[module]?.includes(action))
}

/** The Employee role: their own reimbursements and nothing else, so no dashboard. */
export function onlyReimbursements(grants: Grants | undefined): boolean {
  if (!can(grants, 'reimbursements')) return false
  return Object.entries(grants ?? {}).every(([m, actions]) => m === 'reimbursements' || (actions ?? []).length === 0)
}
