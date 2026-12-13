import { describe, it, expect } from 'vitest'
import { kindToParam, parseKindParam, SPAN_KIND_OPTIONS } from './spanKind'

describe('parseKindParam', () => {
  it('defaults to the entry points when the page has no kind param', () => {
    expect(parseKindParam(null)).toBe('server')
  })

  it('maps "all" to every kind and passes other kinds through', () => {
    expect(parseKindParam('all')).toBe('')
    expect(parseKindParam('client')).toBe('client')
    expect(parseKindParam('')).toBe('')
  })
})

describe('kindToParam', () => {
  it('writes every kind as "all" and keeps a named kind', () => {
    expect(kindToParam('')).toBe('all')
    expect(kindToParam('producer')).toBe('producer')
  })

  it('round-trips every option through the URL', () => {
    for (const { value } of SPAN_KIND_OPTIONS) {
      expect(parseKindParam(kindToParam(value))).toBe(value)
    }
  })
})
