import { describe, expect, it } from 'vitest'
import { signUpSearch } from './signUpSearch'

describe('signUpSearch', () => {
  it('keeps email, company and an app redirect', () => {
    expect(signUpSearch({ email: ' sari+1@maju.id ', company: 'PT Maju & Co', redirect: '/invite?token=x' })).toEqual({
      email: 'sari+1@maju.id',
      company: 'PT Maju & Co',
      redirect: '/invite?token=x',
    })
  })
  it('reads a company that is a number', () => {
    expect(signUpSearch({ company: 212 }).company).toBe('212')
  })
  it('drops what it does not understand', () => {
    expect(signUpSearch({ email: ['a'], company: {}, redirect: '//evil.example', other: 1 })).toEqual({})
    expect(signUpSearch({ email: '  ', company: true })).toEqual({})
    expect(signUpSearch({ company: 'x'.repeat(500) }).company).toHaveLength(200)
  })
})
