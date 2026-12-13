import type { DataSource } from '../dashboardTypes'

/** A time window, as the ISO strings the API takes in `from` and `to`. */
export type TimeRange = { from: string; to: string }

/** Project and range scope shared by every query that reads one project over a window. */
export type RangeScope = TimeRange & { projectId: number }

/** Latency percentiles of a group, in microseconds. */
export type LatencyPercentiles = {
  p50Us: number
  p95Us: number
  p99Us: number
}

/** Errors seen in a group and their share of its calls. */
export type ErrorStats = {
  errorCount: number
  errorRate: number
}

/** The store that answered: rollups count received spans, spans count stored ones. */
export type WithSource = {
  source?: DataSource
}

/** Health check response. */
export type HealthResponse = {
  status: string
  version: string
}

/** One environment of a project and its span count in a range (GET /api/v1/environments). */
export type EnvironmentSummary = {
  environment: string
  spans: number
}
