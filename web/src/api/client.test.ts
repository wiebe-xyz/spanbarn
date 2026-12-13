import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { api, fetchJSON, ApiError } from './client'

// Mock fetch globally
const mockFetch = vi.fn()
vi.stubGlobal('fetch', mockFetch)

describe('fetchJSON', () => {
  const originalLocation = window.location

  beforeEach(() => {
    mockFetch.mockReset()
    // Mock window.location
    Object.defineProperty(window, 'location', {
      value: { ...originalLocation, href: '', pathname: '/dashboard' },
      writable: true,
      configurable: true,
    })
  })

  afterEach(() => {
    Object.defineProperty(window, 'location', {
      value: originalLocation,
      writable: true,
      configurable: true,
    })
  })

  it('returns parsed JSON on success', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: true,
      status: 200,
      text: () => Promise.resolve('{"foo":"bar"}'),
    })

    const result = await fetchJSON<{ foo: string }>('/api/test')
    expect(result).toEqual({ foo: 'bar' })
    expect(mockFetch).toHaveBeenCalledWith('/api/test', expect.objectContaining({
      credentials: 'same-origin',
    }))
  })

  it('redirects to /login on 401', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: false,
      status: 401,
      json: () => Promise.resolve({ error: 'unauthorized' }),
    })

    await expect(fetchJSON('/api/test')).rejects.toThrow(ApiError)
    expect(window.location.href).toBe('/login')
  })

  it('does not redirect if already on /login', async () => {
    Object.defineProperty(window, 'location', {
      value: { ...originalLocation, href: '/login', pathname: '/login' },
      writable: true,
      configurable: true,
    })

    mockFetch.mockResolvedValueOnce({
      ok: false,
      status: 401,
      json: () => Promise.resolve({ error: 'unauthorized' }),
    })

    await expect(fetchJSON('/api/test')).rejects.toThrow(ApiError)
    // href should remain /login — no redirect
    expect(window.location.href).toBe('/login')
  })

  it('throws ApiError with message from response body', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: false,
      status: 400,
      json: () => Promise.resolve({ error: 'bad request' }),
    })

    try {
      await fetchJSON('/api/test')
      expect.fail('should have thrown')
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError)
      expect((err as ApiError).status).toBe(400)
      expect((err as ApiError).message).toBe('bad request')
    }
  })

  it('returns undefined for empty response body', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: true,
      status: 204,
      text: () => Promise.resolve(''),
    })

    const result = await fetchJSON('/api/test')
    expect(result).toBeUndefined()
  })
})

describe('api methods construct correct URLs', () => {
  beforeEach(() => {
    mockFetch.mockReset()
    mockFetch.mockResolvedValue({
      ok: true,
      status: 200,
      text: () => Promise.resolve('[]'),
    })
  })

  it('getServices includes time range params', async () => {
    const { api } = await import('./client')
    await api.getServices('2024-01-01T00:00:00Z', '2024-01-02T00:00:00Z')
    expect(mockFetch).toHaveBeenCalledWith(
      expect.stringContaining('/api/v1/services?'),
      expect.anything(),
    )
    const url = mockFetch.mock.calls[0][0] as string
    expect(url).toContain('from=')
    expect(url).toContain('to=')
  })

  it('getDependencies reads the coverage header', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: true,
      status: 200,
      headers: new Headers({ 'X-Spanbarn-Covered-From': '2026-10-26T13:01:50Z' }),
      text: () => Promise.resolve('[{"target":"db"}]'),
    })
    const { api } = await import('./client')
    const res = await api.getDependencies('2026-10-25T13:00:00Z', '2026-10-26T13:20:00Z')
    expect(res).toEqual({ items: [{ target: 'db' }], coveredFrom: '2026-10-26T13:01:50Z' })
  })

  it('getDatabaseQueries leaves coveredFrom unset without the header', async () => {
    mockFetch.mockResolvedValueOnce({ ok: true, status: 200, headers: new Headers(), text: () => Promise.resolve('[]') })
    const { api } = await import('./client')
    const res = await api.getDatabaseQueries('2026-10-25T13:00:00Z', '2026-10-26T13:20:00Z')
    expect(res).toEqual({ items: [], coveredFrom: undefined })
  })

  it('getOperations includes service in path', async () => {
    const { api } = await import('./client')
    await api.getOperations('my-service', '2024-01-01T00:00:00Z', '2024-01-02T00:00:00Z')
    const url = mockFetch.mock.calls[0][0] as string
    expect(url).toContain('/api/v1/services/my-service/operations')
  })

  it('getTimeseries includes service and operation in path', async () => {
    const { api } = await import('./client')
    await api.getTimeseries('svc', 'op', '2024-01-01T00:00:00Z', '2024-01-02T00:00:00Z')
    const url = mockFetch.mock.calls[0][0] as string
    expect(url).toContain('/api/v1/services/svc/operations/op/timeseries')
  })

  it('searchTraces constructs query params', async () => {
    const { api } = await import('./client')
    await api.searchTraces({
      service: 'svc',
      operation: 'op',
      from: '2024-01-01T00:00:00Z',
      to: '2024-01-02T00:00:00Z',
      limit: 10,
    })
    const url = mockFetch.mock.calls[0][0] as string
    expect(url).toContain('/api/v1/traces?')
    expect(url).toContain('service=svc')
    expect(url).toContain('limit=10')
  })

  it('searchTraces sends minSpans as min_spans', async () => {
    const { api } = await import('./client')
    await api.searchTraces({
      minSpans: 5,
      from: '2024-01-01T00:00:00Z',
      to: '2024-01-02T00:00:00Z',
    })
    const url = mockFetch.mock.calls[0][0] as string
    expect(url).toContain('min_spans=5')
  })

  it('searchTraces sends the page filters and one exclude_operation per exclusion', async () => {
    const { api } = await import('./client')
    await api.searchTraces({
      from: '2024-01-01T00:00:00Z',
      to: '2024-01-02T00:00:00Z',
      sortErrorsFirst: true,
      hasRoot: false,
      orphans: true,
      filter: 'http.status>=500',
      projectId: '7',
      excludeOperations: ['GET /a b', 'GET /c'],
    })
    const q = new URL(mockFetch.mock.calls[0][0] as string, 'http://x').searchParams
    expect(q.get('sort_errors_first')).toBe('true')
    expect(q.get('has_root')).toBe('false')
    expect(q.get('orphans')).toBe('true')
    expect(q.get('filter')).toBe('http.status>=500')
    expect(q.get('project_id')).toBe('7')
    expect(q.getAll('exclude_operation')).toEqual(['GET /a b', 'GET /c'])
  })

  it('searchTraces leaves the new params out when unset', async () => {
    const { api } = await import('./client')
    await api.searchTraces({ from: 'f', to: 't' })
    const url = mockFetch.mock.calls[0][0] as string
    for (const k of ['has_root', 'orphans', 'sort_errors_first', 'filter', 'project_id', 'exclude_operation']) {
      expect(url).not.toContain(k)
    }
  })

  async function urlOf(call: () => Promise<unknown>): Promise<string> {
    mockFetch.mockClear()
    await call()
    // fetchJSON adds the selected environment last; the scope helpers' own order is what is pinned here.
    return (mockFetch.mock.calls[0][0] as string).replace(/&environment=[^&]*$/, '')
  }

  it('scope helpers send their fields in a fixed order, snake_cased, leaving zero and unset ones out where they always did', async () => {
    const { api } = await import('./client')
    const F = '2024-01-01T00:00:00Z'
    const T = '2024-01-02T00:00:00Z'
    const range = { from: F, to: T }
    const w = `from=${encodeURIComponent(F)}&to=${encodeURIComponent(T)}`

    expect(
      await urlOf(() =>
        api.getDashboardCounts({ ...range, projectId: 0, service: 'api', minDurationUs: 0, maxDurationUs: 500 }, 'service', true),
      ),
    ).toBe(`/api/v1/dashboard/counts?${w}&service=api&max_duration_us=500&group_by=service&root_only=true`)
    expect(await urlOf(() => api.getOrphanSpans({ ...range, projectId: 0, limit: 5 }))).toBe(
      `/api/v1/trace-health/orphan-spans?project_id=0&${w}&limit=5`,
    )
    expect(
      await urlOf(() => api.getAttributes({ ...range, projectId: 7, spanName: 'GET /a', key: 'k', maxSpans: 100 })),
    ).toBe(`/api/v1/attributes?project_id=7&${w}&span_name=GET%20%2Fa&key=k&max_spans=100`)
    expect(
      await urlOf(() => api.compareAttributes({ ...range, projectId: 7, selection: '{"a":1}', top: 5 })),
    ).toBe(`/api/v1/attributes/compare?project_id=7&${w}&selection=%7B%22a%22%3A1%7D&top=5`)
    expect(
      await urlOf(() => api.getHeatmap({ ...range, projectId: 7, timeBuckets: 40, durationBuckets: 20, maxSpans: 9 })),
    ).toBe(`/api/v1/heatmap?project_id=7&${w}&time_buckets=40&duration_buckets=20&max_spans=9`)
    expect(
      await urlOf(() =>
        api.analyze({
          ...range,
          projectId: 7,
          filter: '',
          groupBy: ['a', 'b'],
          calcs: ['count', 'p95'],
          orderBy: 'count',
          asc: true,
          limit: 0,
          sample: 20,
          bucket: 60,
        }),
      ),
    ).toBe(
      `/api/v1/analyze?project_id=7&${w}&group_by=a&group_by=b&calc=count&calc=p95&order_by=count&order=asc&sample=20&bucket=60`,
    )
  })

  it('repeats a key once per value and sends label filters after the other params', async () => {
    const { api } = await import('./client')
    expect(await urlOf(() => api.getTraceGroups('F', 'T', undefined, undefined, undefined, undefined, ['a', 'b']))).toBe(
      '/api/v1/traces/groups?from=F&to=T&exclude_operation=a&exclude_operation=b',
    )
    expect(await urlOf(() => api.getMetricTotals('m', 'F', 'T', ['a'], 7, { x: '1' }))).toBe(
      '/api/v1/metrics/totals?name=m&from=F&to=T&project_id=7&group_by=a&label[x]=1',
    )
    expect(
      await urlOf(() =>
        api.getMetricSeries({ name: 'm', from: 'F', to: 'T', limit: 10, projectId: 7, groupBy: ['a', 'b'], labels: { 'k y': 'v/1', e: '' } }),
      ),
    ).toBe('/api/v1/metrics/series?name=m&from=F&to=T&limit=10&project_id=7&group_by=a%2Cb&label[k%20y]=v%2F1&label[e]=')
    expect(await urlOf(() => api.getMetricSeries({ name: 'm', from: 'F', to: 'T' }))).toBe(
      '/api/v1/metrics/series?name=m&from=F&to=T',
    )
  })

  it('getPromptDetail takes one params object', async () => {
    const { api } = await import('./client')
    expect(
      await urlOf(() => api.getPromptDetail({ from: 'F', to: 'T', name: 'p', model: 'm', finishReason: 'stop' })),
    ).toBe('/api/v1/prompts/detail?from=F&to=T&name=p&model=m&finish_reason=stop')
  })

  it('getTrace includes traceId in path', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: true,
      status: 200,
      text: () => Promise.resolve('{"traceId":"abc123","spans":[]}'),
    })
    const { api } = await import('./client')
    await api.getTrace('abc123')
    const url = mockFetch.mock.calls[0][0] as string
    expect(url).toBe('/api/v1/traces/abc123')
  })
})

describe('fetchJSON query_timeout retry', () => {
  beforeEach(() => {
    mockFetch.mockReset()
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  const timeout = () => ({
    ok: false,
    status: 503,
    headers: { get: (h: string) => (h === 'Retry-After' ? '2' : null) },
    json: () => Promise.resolve({ error: 'query_timeout' }),
  })

  it('retries a read until the server has the result', async () => {
    mockFetch
      .mockResolvedValueOnce(timeout())
      .mockResolvedValueOnce(timeout())
      .mockResolvedValueOnce({ ok: true, status: 200, text: () => Promise.resolve('{"n":1}') })

    const p = fetchJSON<{ n: number }>('/api/v1/traces/groups')
    await vi.advanceTimersByTimeAsync(4000)
    await expect(p).resolves.toEqual({ n: 1 })
    expect(mockFetch).toHaveBeenCalledTimes(3)
  })

  it('gives up after the retry budget', async () => {
    mockFetch.mockImplementation(() => Promise.resolve(timeout()))

    const p = fetchJSON('/api/v1/traces/groups')
    const caught = p.catch((e: unknown) => e)
    await vi.advanceTimersByTimeAsync(20000)
    const err = await caught
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(503)
    expect(mockFetch).toHaveBeenCalledTimes(6)
  })

  it('does not retry a write', async () => {
    mockFetch.mockResolvedValueOnce(timeout())

    await expect(fetchJSON('/api/v1/boards', { method: 'POST' })).rejects.toThrow(ApiError)
    expect(mockFetch).toHaveBeenCalledTimes(1)
  })
})

describe('project-scoped helpers', () => {
  beforeEach(() => {
    mockFetch.mockReset()
    mockFetch.mockImplementation(() => Promise.resolve(new Response('[]')))
  })

  it('refuse to run without a project and never read project 1', () => {
    expect(() => api.getSavedQueries(0)).toThrow(/project id/)
    expect(() => api.listTraceExclusions(Number.NaN)).toThrow(/project id/)
    expect(() => api.createTraceExclusion('GET /x', 0)).toThrow(/project id/)
    expect(() => api.createSavedQuery({ projectId: 0, name: 'q' })).toThrow(/project id/)
    expect(mockFetch).not.toHaveBeenCalled()
  })

  it('send the project they were given', async () => {
    await api.listTraceExclusions(7)
    expect(String(mockFetch.mock.calls[0][0])).toContain('project_id=7')
  })

  it('send project_id and every exclusion with the grouped search', async () => {
    await api.getTraceGroups('2026-10-01T00:00:00Z', '2026-10-02T00:00:00Z', undefined, undefined, undefined, 7, ['GET /a', 'GET /b'])
    const url = new URL(String(mockFetch.mock.calls[0][0]), 'http://x')
    expect(url.searchParams.get('project_id')).toBe('7')
    expect(url.searchParams.getAll('exclude_operation')).toEqual(['GET /a', 'GET /b'])
  })
})
