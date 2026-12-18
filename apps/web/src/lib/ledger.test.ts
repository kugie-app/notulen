import { describe, expect, it } from 'vitest'
import { buildAccountTree, flattenTree } from './ledger'
import type { AccountRow } from './types'

const acc = (id: string, code: string, parent: string | null = null): AccountRow => ({
  id,
  business_id: 'b',
  code,
  name: code,
  name_en: '',
  category: 'cash_bank',
  parent_id: parent,
  is_header: false,
  description: '',
  bank_name: '',
  bank_account_number: '',
  bank_account_holder: '',
  is_archived: false,
  created_at: '',
  updated_at: '',
})

describe('buildAccountTree', () => {
  it('nests by parent and orders by code', () => {
    const rows = [acc('c', '1-1002', 'p'), acc('p', '1-1000'), acc('d', '1-1001', 'p'), acc('x', '2-0000'), acc('o', '9-0000', 'missing')]
    const flat = flattenTree(buildAccountTree(rows)).map((n) => `${n.depth}:${n.account.code}`)
    expect(flat).toEqual(['0:1-1000', '1:1-1001', '1:1-1002', '0:2-0000', '0:9-0000'])
  })
})
