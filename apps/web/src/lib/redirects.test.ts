import { describe, expect, it } from 'vitest'
import { isExternal, safeNext, safeRedirect } from './redirects'

const API = 'https://api.notulen.example'

describe('safeRedirect', () => {
  it('allows app paths only', () => {
    expect(safeRedirect('/b/1/reports')).toBe('/b/1/reports')
    expect(safeRedirect('//evil.example')).toBeUndefined()
    expect(safeRedirect('/\\evil.example')).toBeUndefined()
    expect(safeRedirect('https://evil.example')).toBeUndefined()
    expect(safeRedirect(42)).toBeUndefined()
  })
})

describe('safeNext', () => {
  it('accepts app paths', () => {
    expect(safeNext('/b/1', API)).toBe('/b/1')
  })
  it('accepts absolute URLs on the API origin', () => {
    const next = 'https://api.notulen.example/oauth/authorize?client_id=x&state=y'
    expect(safeNext(next, API)).toBe(next)
    expect(safeNext('http://localhost:8091/oauth/authorize', 'http://localhost:8091')).toBe('http://localhost:8091/oauth/authorize')
  })
  it('rejects other origins and tricks', () => {
    expect(safeNext('https://evil.example/oauth', API)).toBeUndefined()
    expect(safeNext('https://api.notulen.example.evil.example/', API)).toBeUndefined()
    expect(safeNext('http://api.notulen.example/', API)).toBeUndefined()
    expect(safeNext('https://api.notulen.example:444/', API)).toBeUndefined()
    expect(safeNext('https://user:pw@api.notulen.example/', API)).toBeUndefined()
    expect(safeNext('javascript:alert(1)', API)).toBeUndefined()
    expect(safeNext('//api.notulen.example/', API)).toBeUndefined()
    expect(safeNext('', API)).toBeUndefined()
    expect(safeNext(undefined, API)).toBeUndefined()
  })
  it('tells external targets apart', () => {
    expect(isExternal('/b/1')).toBe(false)
    expect(isExternal('https://api.notulen.example/x')).toBe(true)
  })
})
