import { useT } from '@notulen/i18n'
import { Field, Label, SegmentedControl, Select, TextField } from '@notulen/ui'

export interface NewBusiness {
  name: string
  sells: 'goods' | 'services' | 'both'
  team_size: '1' | '2-10' | '11-50' | '51+'
  revenue_band: '<500jt' | '500jt-4.8m' | '4.8m-50m' | '>50m'
}

export const emptyBusiness: NewBusiness = { name: '', sells: 'goods', team_size: '1', revenue_band: '<500jt' }

/** Business name plus the three lead questions asked at sign-up. */
export function BusinessFields({ value, onChange, errors, prefix = '' }: { value: NewBusiness; onChange: (v: NewBusiness) => void; errors: Record<string, string>; prefix?: string }) {
  const t = useT()
  const set = <K extends keyof NewBusiness>(k: K, v: NewBusiness[K]) => onChange({ ...value, [k]: v })
  return (
    <>
      <TextField
        label={t('business.name')}
        placeholder={t('business.namePlaceholder')}
        value={value.name}
        onChange={(e) => set('name', e.target.value)}
        error={errors[`${prefix}name`]}
        required
      />
      <Field>
        <Label>{t('business.sells')}</Label>
        <SegmentedControl
          aria-label={t('business.sells')}
          value={value.sells}
          onChange={(v) => set('sells', v)}
          options={[
            { value: 'goods', label: t('business.sells.goods') },
            { value: 'services', label: t('business.sells.services') },
            { value: 'both', label: t('business.sells.both') },
          ]}
        />
      </Field>
      <div className="flex gap-3">
        <Select
          className="flex-1"
          label={t('business.teamSize')}
          value={value.team_size}
          onChange={(v) => set('team_size', v)}
          options={[
            { value: '1', label: t('business.teamSize.1') },
            { value: '2-10', label: t('business.teamSize.2-10') },
            { value: '11-50', label: t('business.teamSize.11-50') },
            { value: '51+', label: t('business.teamSize.51+') },
          ]}
        />
        <Select
          className="flex-1"
          label={t('business.revenue')}
          value={value.revenue_band}
          onChange={(v) => set('revenue_band', v)}
          options={[
            { value: '<500jt', label: t('business.revenue.<500jt') },
            { value: '500jt-4.8m', label: t('business.revenue.500jt-4.8m') },
            { value: '4.8m-50m', label: t('business.revenue.4.8m-50m') },
            { value: '>50m', label: t('business.revenue.>50m') },
          ]}
        />
      </div>
    </>
  )
}
