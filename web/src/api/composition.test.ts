import { describe, it, expect } from 'vitest'
import { api } from './client'
import { dashboardApi } from './dashboard'
import { logsApi } from './logs'
import { metricsApi } from './metrics'
import { settingsApi } from './settings'
import { tracesApi } from './traces'

// client.ts spreads the five area objects into one. A name defined in two areas
// would let the later one replace the earlier without a type error.
describe('api composition', () => {
  it('holds every member of every area exactly once', () => {
    const areas = [dashboardApi, tracesApi, metricsApi, logsApi, settingsApi]
    const names = areas.flatMap((a) => Object.keys(a))
    expect(new Set(names).size).toBe(names.length)
    expect(Object.keys(api).sort()).toEqual([...names].sort())
  })
})
