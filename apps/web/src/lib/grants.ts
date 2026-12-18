import type { Action, Grants, Module } from './types'

/** Whether grants allow action on module. A missing module means no access. */
export function can(grants: Grants | undefined, module: Module, action: Action = 'view'): boolean {
  return Boolean(grants?.[module]?.includes(action))
}
