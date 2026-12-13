import { describe, it, expect, vi, afterEach } from 'vitest'
import { renderHook } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { usePrefetchAdjacent } from './usePrefetchAdjacent'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('usePrefetchAdjacent', () => {
  it('tells the service worker which page is open', () => {
    const postMessage = vi.fn()
    vi.stubGlobal('navigator', { ...navigator, serviceWorker: { controller: { postMessage } } })
    renderHook(() => usePrefetchAdjacent(), {
      wrapper: ({ children }) => <MemoryRouter initialEntries={['/traces']}>{children}</MemoryRouter>,
    })
    expect(postMessage).toHaveBeenCalledWith({ type: 'PREFETCH_ADJACENT', path: '/traces' })
  })

  it('does nothing without a controlling service worker', () => {
    vi.stubGlobal('navigator', { ...navigator, serviceWorker: { controller: null } })
    expect(() =>
      renderHook(() => usePrefetchAdjacent(), {
        wrapper: ({ children }) => <MemoryRouter>{children}</MemoryRouter>,
      }),
    ).not.toThrow()
  })
})
