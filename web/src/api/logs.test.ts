import { describe, it, expect, vi, beforeEach } from 'vitest'
import { logsApi } from './logs'

const mockFetch = vi.fn()
vi.stubGlobal('fetch', mockFetch)

describe('logsApi URLs', () => {
  beforeEach(() => {
    mockFetch.mockReset()
    mockFetch.mockImplementation(() => Promise.resolve(new Response('{}')))
  })

  const url = () => new URL(String(mockFetch.mock.calls[0][0]), 'http://x')

  it('getLogs sends order only when ascending and label filters after the other params', async () => {
    await logsApi.getLogs({ from: 'a', to: 'b', order: 'asc', severity: 'error', labels: { pod: 'p1' }, projectId: 5 } as never)
    const u = url()
    expect(u.pathname).toBe('/api/v1/logs')
    expect(u.searchParams.get('order')).toBe('asc')
    expect(u.searchParams.get('project_id')).toBe('5')
    expect(Array.from(u.searchParams.keys()).pop()).toBe('label[pod]')
    mockFetch.mockClear()
    await logsApi.getLogs({ from: 'a', to: 'b', order: 'desc' } as never)
    expect(url().searchParams.has('order')).toBe(false)
  })

  it('getLogsHistogram sends only the filter fields', async () => {
    await logsApi.getLogsHistogram({ from: 'a', to: 'b', service: 's', search: 'x' } as never)
    const u = url()
    expect(u.pathname).toBe('/api/v1/logs/histogram')
    expect(Array.from(u.searchParams.keys())).toEqual(['service', 'search', 'from', 'to'])
  })
})
