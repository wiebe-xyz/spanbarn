import type { TimeseriesBucket } from '../api/types'

export interface ChartPoint {
  time: string
  p50: number
  p95: number
  p99: number
  count: number
  errorRate: number
  prevP50?: number
  prevP95?: number
  prevP99?: number
  prevCount?: number
  prevErrorRate?: number
}

function errorPercent(b: TimeseriesBucket): number {
  return b.count > 0 ? (b.errorCount / b.count) * 100 : 0
}

// One chart point per bucket: latencies in ms, error rate in percent. With
// compare on, the bucket at the same index of the previous window adds the
// prev* fields.
export function toChartData(timeseries: TimeseriesBucket[], compareTs: TimeseriesBucket[], compare: boolean): ChartPoint[] {
  return timeseries.map((b, i) => {
    const base: ChartPoint = {
      time: new Date(b.bucket).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }),
      p50: b.p50Us / 1000,
      p95: b.p95Us / 1000,
      p99: b.p99Us / 1000,
      count: b.count,
      errorRate: errorPercent(b),
    }
    const prev = compare ? compareTs[i] : undefined
    if (!prev) return base
    return {
      ...base,
      prevP50: prev.p50Us / 1000,
      prevP95: prev.p95Us / 1000,
      prevP99: prev.p99Us / 1000,
      prevCount: prev.count,
      prevErrorRate: errorPercent(prev),
    }
  })
}

export interface LatencyAverages {
  p50: number
  p95: number
  p99: number
}

// Call-weighted averages of the percentile columns, in microseconds.
export function averageLatencies(timeseries: TimeseriesBucket[]): LatencyAverages {
  const total = timeseries.reduce((s, b) => s + b.count, 0)
  if (total === 0) return { p50: 0, p95: 0, p99: 0 }
  const weighted = (pick: (b: TimeseriesBucket) => number) => timeseries.reduce((s, b) => s + pick(b) * b.count, 0) / total
  return { p50: weighted((b) => b.p50Us), p95: weighted((b) => b.p95Us), p99: weighted((b) => b.p99Us) }
}
