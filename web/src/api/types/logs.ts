import type { TimeRange } from './common'

/** A single log entry returned by the logs query API. */
export type LogEntry = {
  id: number
  traceId: string
  spanId: string
  severityNumber: number
  severityText: string
  timeUnixNano: number
  body: string
  attributes: Record<string, unknown>
  ingestedAt: string
}

/** Response from GET /api/v1/logs */
export type LogsResponse = {
  logs: LogEntry[]
  total: number
}

/** One time bucket in a log volume histogram. */
export type LogHistogramBucket = {
  ts: string
  count: number
}

/** Response from GET /api/v1/logs/histogram */
export type LogsHistogramResponse = {
  buckets: LogHistogramBucket[]
}

/** Params for querying logs. */
export type LogsParams = TimeRange & {
  projectId?: number
  traceId?: string
  spanId?: string
  severity?: number
  service?: string
  search?: string
  limit?: number
  offset?: number
  /** Keep logs whose attribute equals the value, for each pair. */
  labels?: Record<string, string>
  /** `asc` returns the oldest log first; the default is newest first. */
  order?: 'asc' | 'desc'
}

/** A user-pinned trace. */
type PinnedTrace = {
  traceId: string
  label: string
  pinnedAt: string
}

/** Response from GET /api/v1/pinned-traces */
export type PinnedTracesResponse = {
  pinned: PinnedTrace[]
}
