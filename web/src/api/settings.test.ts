import { describe, it, expect, vi, beforeEach } from 'vitest'
import { settingsApi } from './settings'

const mockFetch = vi.fn()
vi.stubGlobal('fetch', mockFetch)

describe('settingsApi requests', () => {
  beforeEach(() => {
    mockFetch.mockReset()
    mockFetch.mockImplementation(() => Promise.resolve(new Response('{}')))
  })

  const call = () => mockFetch.mock.calls[0] as [string, RequestInit]

  it('login posts the credentials as JSON', async () => {
    await settingsApi.login('u', 'p')
    const [target, init] = call()
    expect(target).toBe('/api/v1/login')
    expect(init.method).toBe('POST')
    expect(JSON.parse(String(init.body))).toEqual({ username: 'u', password: 'p' })
  })

  it('createBoard defaults the range to 24h and no refresh', async () => {
    await settingsApi.createBoard(3, 'ops')
    expect(JSON.parse(String(call()[1].body))).toEqual({ projectId: 3, name: 'ops', timeRange: '24h', refreshSeconds: 0 })
  })

  it('reorderPanels puts the order under panelIds', async () => {
    await settingsApi.reorderPanels(1, [3, 2])
    const [target, init] = call()
    expect(target).toBe('/api/v1/boards/1/panels/order')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({ panelIds: [3, 2] })
  })

  it('listAlerts leaves project_id out for 0 and listReleases sends the range', async () => {
    await settingsApi.listAlerts()
    expect(call()[0]).toBe('/api/v1/alerts')
    mockFetch.mockClear()
    await settingsApi.listReleases(2, 'a', 'b')
    const u = new URL(call()[0], 'http://x')
    expect(u.searchParams.get('project_id')).toBe('2')
    expect(u.searchParams.get('from')).toBe('a')
  })
})
