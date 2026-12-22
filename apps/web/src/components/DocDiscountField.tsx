import { useState } from 'react'
import { ErrorText, MoneyInput, SegmentedControl } from '@notulen/ui'
import type { CalcDiscount } from '../lib/tax'
import { QtyInput } from './InventoryLines'

const set = (v: string) => (Number(v) || 0) !== 0

/** Discount on a whole document, as a percent or in rupiah. */
export function DocDiscountField({ label, value, onChange, error }: { label: string; value: CalcDiscount; onChange: (v: CalcDiscount) => void; error?: string }) {
  // The value says which one it is; the choice only matters while it is empty.
  const [chosen, setChosen] = useState<'percent' | 'amount'>('percent')
  const mode = set(value.percent) ? 'percent' : set(value.amount) ? 'amount' : chosen
  const change = (m: 'percent' | 'amount', v: string) => {
    setChosen(m)
    onChange({ percent: m === 'percent' ? v || '0' : '0', amount: m === 'amount' ? v || '0' : '0' })
  }
  return (
    <>
      <div className="flex items-end gap-2">
        <SegmentedControl
          size="sm"
          aria-label={label}
          value={mode}
          onChange={(m) => change(m, '')}
          options={[
            { value: 'percent', label: '%' },
            { value: 'amount', label: 'Rp' },
          ]}
        />
        <div className="flex-1">
          {mode === 'percent' ? (
            <QtyInput label={label} value={set(value.percent) ? value.percent : ''} suffix="%" onChange={(v) => change('percent', v.replace('-', ''))} />
          ) : (
            <MoneyInput label={label} value={set(value.amount) ? value.amount : ''} onChange={(v) => change('amount', v)} />
          )}
        </div>
      </div>
      {error && <ErrorText>{error}</ErrorText>}
    </>
  )
}
