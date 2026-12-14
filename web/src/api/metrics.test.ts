import { describe, it, expect, vi, beforeEach } from 'vitest'
import { metricsApi } from './metrics'

const mockFetch = vi.fn()
vi.stubGlobal('fetch', mockFetch)

describe('metricsApi URLs', () => {
  beforeEach(() => {
    mockFetch.mockReset()
    mockFetch.mockImplementation(() => Promise.resolve(new Response('{}')))
  })

  const url = () => new URL(String(mockFetch.mock.calls[0][0]), 'http://x')

  it('getMetricSeries joins group_by and sends one label[key] per label', async () => {
    await metricsApi.getMetricSeries({ name: 'm', from: 'a', to: 'b', groupBy: ['x', 'y'], labels: { env: 'prod' }, projectId: 2 })
    const u = url()
    expect(u.pathname).toBe('/api/v1/metrics/series')
    expect(u.searchParams.get('group_by')).toBe('x,y')
    expect(u.searchParams.get('label[env]')).toBe('prod')
    expect(u.searchParams.get('project_id')).toBe('2')
  })

  it('getMetricTotals leaves group_by and project_id out when empty', async () => {
    await metricsApi.getMetricTotals('m', 'a', 'b', [])
    const u = url()
    expect(u.searchParams.has('group_by')).toBe(false)
    expect(u.searchParams.has('project_id')).toBe(false)
  })

  it('getWebVitalsTimeseries sends page, metric and interval', async () => {
    await metricsApi.getWebVitalsTimeseries('/home', 'LCP', 'a', 'b', '5m')
    const u = url()
    expect(u.pathname).toBe('/api/v1/web-vitals/timeseries')
    expect(u.searchParams.get('page')).toBe('/home')
    expect(u.searchParams.get('interval')).toBe('5m')
  })
})
