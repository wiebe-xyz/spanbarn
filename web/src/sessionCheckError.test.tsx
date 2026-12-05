import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AuthGate } from './components/AuthGate'
import { installErrorHandlers } from './instrumentation'

// jsdom has no PromiseRejectionEvent; the handler only reads `reason`.
function raiseUnhandled(reason: unknown) {
  window.dispatchEvent(Object.assign(new Event('unhandledrejection'), { reason }))
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('session check hit by a network error', () => {
  it('renders the page and reports no unhandled rejection for that error', async () => {
    const failure = new TypeError('Failed to fetch')
    const fetchMock = vi.fn((url: string) =>
      url.startsWith('/api/v1/me') ? Promise.reject(failure) : Promise.resolve({ ok: true, status: 200 }),
    )
    vi.stubGlobal('fetch', fetchMock)
    const reports = () => fetchMock.mock.calls.filter(([url]) => url === '/api/v1/client-errors')
    installErrorHandlers()

    render(
      <AuthGate>
        <p>dashboard</p>
      </AuthGate>,
    )
    expect(await screen.findByText('dashboard')).toBeTruthy()

    raiseUnhandled(failure)
    expect(reports()).toHaveLength(0)

    // Another request failing the same way is still reported.
    raiseUnhandled(new TypeError('Failed to fetch'))
    expect(reports()).toHaveLength(1)
  })
})
