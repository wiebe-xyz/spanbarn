import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, waitFor, act } from '@testing-library/react'
import { usePinnedTrace } from './usePinnedTrace'
import { api } from '../api/client'

vi.mock('../api/client', () => ({
  api: {
    getPinnedTraces: vi.fn(),
    pinTrace: vi.fn(),
    unpinTrace: vi.fn(),
  },
}))

const TRACE = 'abcdef0123456789abcdef0123456789'

describe('usePinnedTrace', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.getPinnedTraces).mockResolvedValue({ pinned: [] } as never)
    vi.mocked(api.pinTrace).mockResolvedValue(undefined as never)
    vi.mocked(api.unpinTrace).mockResolvedValue(undefined as never)
  })

  it('reads the pin and its label for the trace', async () => {
    vi.mocked(api.getPinnedTraces).mockResolvedValue({
      pinned: [{ traceId: 'other', label: 'x' }, { traceId: TRACE, label: 'checkout' }],
    } as never)
    const { result } = renderHook(() => usePinnedTrace(TRACE, 'GET /a'))
    await waitFor(() => expect(result.current.pinned).toBe(true))
    expect(result.current.pinLabel).toBe('checkout')
  })

  it('pins with the trace name as the label', async () => {
    const { result } = renderHook(() => usePinnedTrace(TRACE, 'GET /a'))
    await act(() => result.current.toggle())
    expect(api.pinTrace).toHaveBeenCalledWith(TRACE, 'GET /a')
    expect(result.current.pinned).toBe(true)
    expect(result.current.pinLabel).toBe('GET /a')
    expect(result.current.pinning).toBe(false)
  })

  it('labels a nameless trace with the first eight characters of its id', async () => {
    const { result } = renderHook(() => usePinnedTrace(TRACE, ''))
    await act(() => result.current.toggle())
    expect(api.pinTrace).toHaveBeenCalledWith(TRACE, 'abcdef01')
  })

  it('unpins a pinned trace and clears the label', async () => {
    vi.mocked(api.getPinnedTraces).mockResolvedValue({ pinned: [{ traceId: TRACE, label: 'l' }] } as never)
    const { result } = renderHook(() => usePinnedTrace(TRACE, 'n'))
    await waitFor(() => expect(result.current.pinned).toBe(true))
    await act(() => result.current.toggle())
    expect(api.unpinTrace).toHaveBeenCalledWith(TRACE)
    expect(result.current.pinned).toBe(false)
    expect(result.current.pinLabel).toBe('')
  })

  it('keeps the state when the call fails', async () => {
    vi.mocked(api.pinTrace).mockRejectedValue(new Error('boom'))
    const { result } = renderHook(() => usePinnedTrace(TRACE, 'n'))
    await act(() => result.current.toggle())
    expect(result.current.pinned).toBe(false)
    expect(result.current.pinning).toBe(false)
  })
})
