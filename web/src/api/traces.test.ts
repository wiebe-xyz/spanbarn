import { describe, it, expect, vi, beforeEach } from 'vitest'
import { tracesApi } from './traces'

const mockFetch = vi.fn()
vi.stubGlobal('fetch', mockFetch)

describe('tracesApi URLs', () => {
  beforeEach(() => {
    mockFetch.mockReset()
    mockFetch.mockImplementation(() => Promise.resolve(new Response('[]')))
  })

  const url = () => new URL(String(mockFetch.mock.calls[0][0]), 'http://x')

  it('analyze snake_cases the scope and turns asc into order=asc', async () => {
    await tracesApi.analyze({ projectId: 3, from: 'a', to: 'b', groupBy: 'service', calcs: ['count'], asc: true } as never)
    const u = url()
    expect(u.pathname).toBe('/api/v1/analyze')
    expect(u.searchParams.get('project_id')).toBe('3')
    expect(u.searchParams.get('group_by')).toBe('service')
    expect(u.searchParams.get('order')).toBe('asc')
  })

  it('getTrace escapes the trace id', async () => {
    await tracesApi.getTrace('a/b')
    expect(url().pathname).toBe('/api/v1/traces/a%2Fb')
  })

  it('unpinTrace sends the project only when set', async () => {
    await tracesApi.unpinTrace('t1')
    expect(url().search).toBe('')
    mockFetch.mockClear()
    await tracesApi.unpinTrace('t1', 4)
    expect(url().searchParams.get('project_id')).toBe('4')
    expect(mockFetch.mock.calls[0][1]).toMatchObject({ method: 'DELETE' })
  })

  it('createSavedQuery posts the project it was given', async () => {
    await tracesApi.createSavedQuery({ projectId: 9, name: 'q' })
    expect(JSON.parse(String(mockFetch.mock.calls[0][1].body))).toMatchObject({ projectId: 9, name: 'q' })
  })
})
