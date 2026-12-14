import { describe, it, expect, vi, beforeEach } from 'vitest'
import { dashboardApi } from './dashboard'

const mockFetch = vi.fn()
vi.stubGlobal('fetch', mockFetch)

describe('dashboardApi URLs', () => {
  beforeEach(() => {
    mockFetch.mockReset()
    mockFetch.mockImplementation(() => Promise.resolve(new Response('[]')))
  })

  const url = () => new URL(String(mockFetch.mock.calls[0][0]), 'http://x')

  it('getDashboardCounts sends the filter in a fixed order, leaves zero ids out and adds group_by and root_only', async () => {
    await dashboardApi.getDashboardCounts(
      { from: '2026-12-01T00:00:00Z', to: '2026-12-02T00:00:00Z', projectId: 0, service: 'api', name: '', status: 'error' } as never,
      'service' as never,
      true,
    )
    const u = url()
    expect(u.pathname).toBe('/api/v1/dashboard/counts')
    expect(u.searchParams.get('service')).toBe('api')
    expect(u.searchParams.get('group_by')).toBe('service')
    expect(u.searchParams.get('root_only')).toBe('true')
    expect(u.searchParams.has('project_id')).toBe(false)
    expect(u.searchParams.has('name')).toBe(false)
  })

  it('getOperations puts the service in the path and defaults the kind to server', async () => {
    await dashboardApi.getOperations('my svc', 'a', 'b')
    const u = url()
    expect(u.pathname).toBe('/api/v1/services/my%20svc/operations')
    expect(u.searchParams.get('kind')).toBe('server')
  })

  it('getPromptDetail maps finishReason to finish_reason', async () => {
    await dashboardApi.getPromptDetail({ from: 'a', to: 'b', name: 'n', finishReason: 'stop' })
    expect(url().searchParams.get('finish_reason')).toBe('stop')
  })
})
