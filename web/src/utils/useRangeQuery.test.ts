import { describe, it, expect } from 'vitest'
import { renderHook, act, waitFor } from '@testing-library/react'
import { useRangeQuery } from './useRangeQuery'

type Deferred<T> = { promise: Promise<T>; resolve: (v: T) => void; reject: (e: unknown) => void }
function deferred<T>(): Deferred<T> {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

describe('useRangeQuery', () => {
  it('loads on mount and again, with loading, when the key changes', async () => {
    const calls: string[] = []
    const { result, rerender } = renderHook(
      ({ key }) => useRangeQuery(key, async () => { calls.push(key); return `rows for ${key}` }),
      { initialProps: { key: '1h' } },
    )
    expect(result.current.loading).toBe(true)
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.data).toBe('rows for 1h')

    rerender({ key: '24h' })
    // The new key shows loading at once, with the old rows still in hand.
    expect(result.current.loading).toBe(true)
    expect(result.current.data).toBe('rows for 1h')
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.data).toBe('rows for 24h')
    expect(calls).toEqual(['1h', '24h'])
  })

  it('refreshes without loading', async () => {
    let n = 0
    const { result } = renderHook(() => useRangeQuery('1h', async () => ++n))
    await waitFor(() => expect(result.current.data).toBe(1))

    const firstRefresh = result.current.refresh
    n = 10
    act(() => result.current.refresh())
    // Between the request and its response the old rows stay and loading stays off.
    expect(result.current.loading).toBe(false)
    expect(result.current.data).toBe(1)
    await waitFor(() => expect(result.current.data).toBe(11))
    expect(result.current.refresh).toBe(firstRefresh)
  })

  it('drops the response of a superseded request', async () => {
    const slow = deferred<string>()
    const fast = deferred<string>()
    const { result, rerender } = renderHook(
      ({ key }) => useRangeQuery(key, () => (key === 'a' ? slow.promise : fast.promise)),
      { initialProps: { key: 'a' } },
    )
    rerender({ key: 'b' })
    await act(async () => fast.resolve('from b'))
    await waitFor(() => expect(result.current.data).toBe('from b'))
    await act(async () => slow.resolve('from a'))
    expect(result.current.data).toBe('from b')
    expect(result.current.loading).toBe(false)
  })

  it('keeps the rows and ends loading when a fetch is rejected', async () => {
    let fail = false
    const { result, rerender } = renderHook(
      ({ key }) => useRangeQuery(key, async () => {
        if (fail) throw new Error('down')
        return 'ok'
      }),
      { initialProps: { key: 'a' } },
    )
    await waitFor(() => expect(result.current.data).toBe('ok'))
    fail = true
    rerender({ key: 'b' })
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.data).toBe('ok')
  })
})
