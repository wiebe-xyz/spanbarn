import { describe, it, expect } from 'vitest'
import { pageRoutes } from './routes'

describe('pageRoutes', () => {
  it('has one index route and a unique path for every other page', () => {
    const paths = pageRoutes.map((r) => ('index' in r ? 'index' : r.path))
    expect(paths.filter((p) => p === 'index')).toHaveLength(1)
    expect(new Set(paths).size).toBe(paths.length)
  })

  it('keeps the pages that deep links and the nav depend on', () => {
    const paths = pageRoutes.flatMap((r) => ('path' in r ? [r.path] : []))
    for (const p of ['services/:service/operations/:operation', 'traces/:traceId', 'boards/:id', 'prompts/:name', 'claude-code/:sessionId', 'settings', 'account']) {
      expect(paths).toContain(p)
    }
    expect(paths).not.toContain('profile')
  })
})
