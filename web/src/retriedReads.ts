// A read past the server's budget answers 503 query_timeout and the API client
// retries it. The client marks those requests here, so the fetch wrapper does
// not send an answer that is about to be retried as a client error.
const retried = new WeakSet<RequestInit>()

export function markRetriedRead(request: RequestInit): void {
  retried.add(request)
}

export async function isRetriedQueryTimeout(request: RequestInit | undefined, res: Response): Promise<boolean> {
  if (!request || res.status !== 503 || !retried.has(request)) return false
  try {
    // The clone happens before the first await, ahead of the caller's read.
    const body = await res.clone().json()
    return body?.error === 'query_timeout'
  } catch {
    return false
  }
}
