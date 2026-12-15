import { describe, it, expect, vi, afterEach } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { useTrace } from './useTrace'

afterEach(() => vi.unstubAllGlobals())

describe('useTrace', () => {
  it('loads the trace by id', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ traceId: 't1', spans: [] }) })
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useTrace('t1'))
    expect(result.current.loading).toBe(true)
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/traces/t1')
    expect(result.current.trace?.traceId).toBe('t1')
    expect(result.current.error).toBeNull()
  })

  it('reports the HTTP status of a failed load', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status: 404 }))
    const { result } = renderHook(() => useTrace('t1'))
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.error).toBe('HTTP 404')
    expect(result.current.trace).toBeNull()
  })

  it('stays loading and fetches nothing without an id', () => {
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useTrace(undefined))
    expect(result.current.loading).toBe(true)
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
