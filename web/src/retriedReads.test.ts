import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { fetchJSON } from './api/client'
import { initInstrumentation } from './instrumentation'

const server = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>()
const timeout = () =>
  new Response('{"error":"query_timeout"}', { status: 503, headers: { 'Retry-After': '2' } })
const reports = () => server.mock.calls.filter(([url]) => url === '/api/v1/client-errors')
const answer = (read: () => Response) =>
  server.mockImplementation((url) =>
    Promise.resolve(url.startsWith('/api/v1/traces') ? read() : new Response(null, { status: 202 })),
  )

// Steps the retry waits until the read settles, however long each body takes.
async function settle(read: Promise<unknown>): Promise<unknown> {
  let done = false
  const outcome = read.catch((e: unknown) => e).finally(() => {
    done = true
  })
  while (!done) await vi.advanceTimersByTimeAsync(2000)
  return outcome
}

beforeAll(() => {
  vi.useFakeTimers()
  vi.stubGlobal('fetch', server)
  initInstrumentation()
})

// The braces matter: vitest runs a function returned from beforeEach as its
// teardown, and mockReset returns the mock.
beforeEach(() => {
  server.mockReset()
})

afterAll(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('client error reports for query_timeout', () => {
  it('reports nothing for a read that succeeds on a retry', async () => {
    const answers = [timeout(), timeout(), new Response('{"n":1}')]
    answer(() => answers.shift()!)

    await expect(settle(fetchJSON('/api/v1/traces/groups'))).resolves.toEqual({ n: 1 })
    expect(reports()).toHaveLength(0)
  })

  it('reports once when the client gives up', async () => {
    answer(timeout)

    await settle(fetchJSON('/api/v1/traces/groups'))

    await vi.waitFor(() => expect(reports()).toHaveLength(1))
  })

  it('reports a query_timeout that nothing retries', async () => {
    answer(timeout)

    await fetch('/api/v1/traces/abc')

    await vi.waitFor(() => expect(reports()).toHaveLength(1))
  })

  it('reports another 503 on a read the client would retry', async () => {
    answer(() => new Response('{"error":"session lookup failed, retry"}', { status: 503 }))

    await expect(fetchJSON('/api/v1/traces/groups')).rejects.toThrow('session lookup failed')

    await vi.waitFor(() => expect(reports()).toHaveLength(1))
  })
})
