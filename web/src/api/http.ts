import { withEnvironment } from '../environment'
import { markRetriedRead } from '../retriedReads'

export class ApiError extends Error {
  status: number
  /** How long the server asked the client to wait before retrying. */
  retryAfterMs?: number
  /** The server's explanation of a refusal, when it sent one. */
  details?: string

  constructor(status: number, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

// scheduleSessionRefresh fires a throttled, fire-and-forget POST that lets
// the backend rotate the OIDC tokens on the session row. Read-only replicas
// serve stale sessions with an X-Session-Refresh-Due header; the POST is
// routed to the writer by the ingress method rule.
let lastSessionRefresh = 0
function scheduleSessionRefresh(): void {
  const now = Date.now()
  if (now - lastSessionRefresh < 30_000) return
  lastSessionRefresh = now
  void fetch('/api/v1/session/refresh', {
    method: 'POST',
    credentials: 'same-origin',
  }).catch(() => undefined)
}

async function fetchJSONOnce<T>(
  url: string,
  init?: RequestInit,
  onHeaders?: (headers: Headers) => void,
  retriesQueryTimeout = false,
): Promise<T> {
  const request: RequestInit = {
    headers: { 'Content-Type': 'application/json', ...init?.headers },
    credentials: 'same-origin',
    ...init,
  }
  if (retriesQueryTimeout) markRetriedRead(request)
  const res = await fetch(url, request)

  // Optional chaining: unit tests stub fetch with plain objects lacking headers.
  if (res.headers?.get('X-Session-Refresh-Due') === '1') {
    scheduleSessionRefresh()
  }

  if (res.status === 401) {
    if (!window.location.pathname.includes('/login')) {
      window.location.href = '/login'
    }
    throw new ApiError(401, 'Unauthorized')
  }

  if (!res.ok) {
    let msg = `HTTP ${res.status}`
    let details: string | undefined
    try {
      const body = await res.json()
      if (body.error) msg = body.error
      if (typeof body.details === 'string' && body.details) details = body.details
    } catch {
      // ignore parse errors
    }
    const err = new ApiError(res.status, msg)
    err.details = details
    const retryAfter = Number(res.headers?.get('Retry-After'))
    if (retryAfter > 0) err.retryAfterMs = retryAfter * 1000
    throw err
  }

  if (res.headers) onHeaders?.(res.headers)
  const text = await res.text()
  if (!text) return undefined as T
  return JSON.parse(text) as T
}

// A read that outruns the server's budget answers 503 query_timeout while the
// server keeps scanning into its cache, so a retry joins that scan or reads its
// result. The retries cover the server's 60s scan budget.
const QUERY_TIMEOUT_RETRIES = 5
const QUERY_TIMEOUT_DEFAULT_WAIT_MS = 2000

function isQueryTimeout(err: unknown): err is ApiError {
  return err instanceof ApiError && err.status === 503 && err.message === 'query_timeout'
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

export async function fetchJSON<T>(
  url: string,
  init?: RequestInit,
  onHeaders?: (headers: Headers) => void,
): Promise<T> {
  const isRead = !init?.method || init.method.toUpperCase() === 'GET'
  const target = isRead ? withEnvironment(url) : url
  for (let attempt = 0; ; attempt++) {
    const retries = isRead && attempt < QUERY_TIMEOUT_RETRIES
    try {
      return await fetchJSONOnce<T>(target, init, onHeaders, retries)
    } catch (err) {
      if (!retries || !isQueryTimeout(err) || init?.signal?.aborted) {
        throw err
      }
      await sleep(err.retryAfterMs ?? QUERY_TIMEOUT_DEFAULT_WAIT_MS)
    }
  }
}

/**
 * A list read from the range's newest spans. coveredFrom is set when the range
 * held more spans than the server reads, so the list covers only coveredFrom
 * to the range end.
 */
export interface CoveredList<T> {
  items: T[]
  coveredFrom?: string
}

export async function fetchCoveredList<T>(url: string): Promise<CoveredList<T>> {
  let coveredFrom: string | undefined
  const items = await fetchJSON<T[]>(url, undefined, (h) => {
    coveredFrom = h.get('X-Spanbarn-Covered-From') ?? undefined
  })
  return { items: items ?? [], coveredFrom }
}
