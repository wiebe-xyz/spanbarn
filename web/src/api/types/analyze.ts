import type { RangeScope } from './common'

/** Project, range and filter (JSON) for a duration heatmap. */
export type HeatmapScope = RangeScope & {
  /** The spans to plot, as serialized filter JSON. Empty plots every span of the project. */
  filter?: string
  timeBuckets?: number
  durationBuckets?: number
  maxSpans?: number
}

type HeatmapCell = { time: number; duration: number; count: number }

export type HeatmapResult = {
  from: string
  to: string
  timeBuckets: number
  durationBuckets: number
  /** Width of one time bucket in microseconds, on the span start time. */
  bucketMicros: number
  /** durationBuckets + 1 ascending log-scale edges in microseconds. Empty when no span matched. */
  durationEdgesUs: number[]
  /** Non-empty cells only. */
  cells: HeatmapCell[]
  scanned: number
  /** True when the scan stopped at maxSpans, so older spans are missing. */
  capped: boolean
  maxSpans: number
}

/** Query of the group-by view. The wire names of calcs are listed in analyze/model.ts. */
export type AnalyzeParams = RangeScope & {
  /** The shared filter model as JSON. */
  filter?: string
  groupBy: string[]
  calcs: string[]
  orderBy?: string
  asc?: boolean
  limit?: number
  /** Keep 1 span in N. Unset or 0 samples only when the scan exceeds the row cap. */
  sample?: number
  /** Bucket length in seconds, series only. */
  bucket?: number
}

export type AnalyzeRow = {
  group: string[]
  other?: boolean
  count: number
  /** One value per calc. Durations are microseconds and error_rate is a fraction. */
  values: number[]
  /** Filter that selects the spans of this group. Absent on the other row. */
  drill?: unknown
}

export type AnalyzeResponse = {
  groupBy: string[]
  calcs: string[]
  rows: AnalyzeRow[]
  other?: AnalyzeRow
  scanned: number
  sampleEvery: number
  truncated: boolean
  maxSpans: number
}

type AnalyzeSeriesLine = {
  group: string[]
  other?: boolean
  values: (number | null)[]
}

export type AnalyzeSeriesResponse = {
  groupBy: string[]
  calc: string
  bucketSeconds: number
  /** Bucket starts in unix seconds. */
  buckets: number[]
  series: AnalyzeSeriesLine[]
  scanned: number
  sampleEvery: number
  truncated: boolean
  maxSpans: number
}
