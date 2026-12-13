import { describe, expect, it } from 'vitest'
import { defaultFilters } from './tracesFilters'
import { groupsQuery, statusParam, tracesQuery } from './tracesQuery'

const filters = () => ({ ...defaultFilters(), from: '2026-10-01T10:00', to: '2026-10-01T11:00' })

describe('statusParam', () => {
  it('treats empty and all as no filter', () => {
    expect(statusParam('')).toBeUndefined()
    expect(statusParam('all')).toBeUndefined()
    expect(statusParam('error')).toBe('error')
  })
})

describe('groupsQuery', () => {
  it('sends only what is set, with the duration in microseconds', () => {
    const q = groupsQuery({ ...filters(), service: 'web', minDurationMs: '2.5', project: '3' }, ['GET /health'])
    expect(q).toMatchObject({ service: 'web', minDurationUs: 2500, projectId: '3', excludeOperations: ['GET /health'] })
    expect(q.status).toBeUndefined()
    expect(q.from).toBe(new Date('2026-10-01T10:00').toISOString())
  })

  it('leaves out a zero or empty minimum duration', () => {
    expect(groupsQuery(filters(), []).minDurationUs).toBeUndefined()
    expect(groupsQuery({ ...filters(), minDurationMs: '0' }, []).minDurationUs).toBeUndefined()
    expect(groupsQuery({ ...filters(), minDurationMs: '0.0004' }, []).minDurationUs).toBeUndefined()
  })
})

describe('tracesQuery', () => {
  it('carries the page and the structure filters', () => {
    const q = tracesQuery({ ...filters(), structure: 'rootless', minSpans: '4', minDurationMs: '1' }, [], 50, 100)
    expect(q).toMatchObject({ limit: 50, offset: 100, sortErrorsFirst: true, hasRoot: false, minSpans: 4, minDurationUs: 1000, rootOnly: true })
    expect(q.orphans).toBeUndefined()
  })

  it('maps orphans, all traces and an empty filter', () => {
    const q = tracesQuery({ ...filters(), structure: 'orphans', rootOnly: false, minSpans: '0' }, [], 50, 0)
    expect(q).toMatchObject({ orphans: true })
    expect(q.rootOnly).toBeUndefined()
    expect(q.hasRoot).toBeUndefined()
    expect(q.minSpans).toBeUndefined()
    expect(q.filter).toBeUndefined()
  })
})
