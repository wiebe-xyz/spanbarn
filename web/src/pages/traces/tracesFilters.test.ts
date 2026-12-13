import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defaultFilters, filtersFromParams, filtersToParams, offsetFromParams } from './tracesFilters'

describe('tracesFilters', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date(2026, 9, 1, 12, 30))
  })
  afterEach(() => vi.useRealTimers())

  it('defaults to the last hour of root traces in local time', () => {
    const d = defaultFilters()
    expect(d.from).toBe('2026-10-01T11:30')
    expect(d.to).toBe('2026-10-01T12:30')
    expect(d.rootOnly).toBe(true)
    expect(d.structure).toBe('')
  })

  it('writes only what differs from the empty filter, always with the range', () => {
    expect(filtersToParams(defaultFilters()).toString()).toBe(
      new URLSearchParams({ from: '2026-10-01T11:30', to: '2026-10-01T12:30' }).toString(),
    )
  })

  it('round-trips every field through the URL', () => {
    const url = new URLSearchParams({
      service: 'web',
      operation: 'GET /ok',
      status: 'error',
      minDurationMs: '25',
      minSpans: '3',
      rootOnly: 'false',
      structure: 'orphans',
      filter: JSON.stringify({ match: 'and', filters: [{ key: 'http.route', op: '=', value: '/x' }] }),
      project: '7',
      from: '2026-09-30T08:00',
      to: '2026-09-30T09:00',
    })
    const filters = filtersFromParams(url)
    expect(filters.structure).toBe('orphans')
    expect(filters.rootOnly).toBe(false)
    expect(filters.expr.filters).toHaveLength(1)
    const back = filtersToParams(filters)
    for (const key of ['service', 'operation', 'status', 'minDurationMs', 'minSpans', 'rootOnly', 'structure', 'filter', 'project', 'from', 'to']) {
      expect(back.get(key)).toBe(url.get(key))
    }
  })

  it('falls back to the defaults for missing or unknown values', () => {
    const filters = filtersFromParams(new URLSearchParams({ structure: 'bogus', filter: '{not json' }))
    expect(filters.structure).toBe('')
    expect(filters.expr.filters).toHaveLength(0)
    expect(filters.from).toBe('2026-10-01T11:30')
    expect(filters.rootOnly).toBe(true)
  })

  it('reads the offset and treats anything unusable as the first page', () => {
    expect(offsetFromParams(new URLSearchParams({ offset: '100' }))).toBe(100)
    expect(offsetFromParams(new URLSearchParams({ offset: 'x' }))).toBe(0)
    expect(offsetFromParams(new URLSearchParams())).toBe(0)
  })
})
