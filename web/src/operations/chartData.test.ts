import { describe, expect, it } from 'vitest'
import type { TimeseriesBucket } from '../api/types'
import { averageLatencies, toChartData } from './chartData'

function bucket(over: Partial<TimeseriesBucket> = {}): TimeseriesBucket {
  return {
    bucket: '2026-12-14T10:00:00Z',
    count: 10,
    errorCount: 2,
    p50Us: 1000,
    p95Us: 2000,
    p99Us: 3000,
    source: 'rollups',
    ...over,
  } as TimeseriesBucket
}

describe('toChartData', () => {
  it('converts latencies to ms and the error rate to percent', () => {
    const [p] = toChartData([bucket()], [], false)
    expect(p).toMatchObject({ p50: 1, p95: 2, p99: 3, count: 10, errorRate: 20 })
    expect(p.prevP50).toBeUndefined()
  })

  it('reads a bucket without calls as a 0% error rate', () => {
    const [p] = toChartData([bucket({ count: 0, errorCount: 0 })], [], false)
    expect(p.errorRate).toBe(0)
  })

  it('adds the previous window by index when compare is on', () => {
    const prev = bucket({ count: 4, errorCount: 1, p50Us: 500, p95Us: 600, p99Us: 700 })
    const [p] = toChartData([bucket()], [prev], true)
    expect(p).toMatchObject({ prevP50: 0.5, prevP95: 0.6, prevP99: 0.7, prevCount: 4, prevErrorRate: 25 })
  })

  it('leaves the previous fields off when compare is off or the window is shorter', () => {
    const prev = bucket()
    expect(toChartData([bucket()], [prev], false)[0].prevCount).toBeUndefined()
    const points = toChartData([bucket(), bucket()], [prev], true)
    expect(points[0].prevCount).toBe(10)
    expect(points[1].prevCount).toBeUndefined()
  })
})

describe('averageLatencies', () => {
  it('weights each percentile by the calls of its bucket', () => {
    const avg = averageLatencies([bucket({ count: 1, p50Us: 100 }), bucket({ count: 3, p50Us: 500 })])
    expect(avg.p50).toBe(400)
  })

  it('is zero with no calls', () => {
    expect(averageLatencies([])).toEqual({ p50: 0, p95: 0, p99: 0 })
    expect(averageLatencies([bucket({ count: 0 })])).toEqual({ p50: 0, p95: 0, p99: 0 })
  })
})
