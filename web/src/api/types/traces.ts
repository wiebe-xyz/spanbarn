import type { ErrorStats, LatencyPercentiles, TimeRange, WithSource } from './common'

/** Aggregated metrics for a single service. */
export type ServiceSummary = ErrorStats &
  LatencyPercentiles &
  WithSource & {
    service: string
    spanCount: number
  }

/** Aggregated metrics for a single operation within a service. */
export type OperationSummary = ErrorStats &
  LatencyPercentiles & {
    operation: string
    resource: string
    kind: string
    spanCount: number
  }

/** Entry-point metrics of one service.version of a service. */
export type VersionSummary = ErrorStats &
  LatencyPercentiles & {
    version: string
    firstSeen: string
    lastSeen: string
    spanCount: number
  }

/** A single time-series bucket of metrics. */
export type TimeseriesBucket = LatencyPercentiles &
  WithSource & {
    bucket: string
    count: number
    errorCount: number
  }

/** Summary of a single trace for listing. */
export type TraceSummary = {
  traceId: string
  rootSpanName: string
  rootService: string
  durationUs: number
  spanCount: number
  status: string
  startTime: string
  rootModel?: string
  promptCount?: number
  /** false: no span without a parent. null: not computed yet (older rows). rootSpanName is empty when false. */
  hasRoot?: boolean | null
  /** Spans whose parent is absent from the trace. */
  orphanCount?: number
  /** false: retention evicted every span, so the trace detail is gone. */
  spansAvailable?: boolean
}

/** Spans whose parent was never ingested, grouped by name, kind and service. */
export type OrphanSpanGroup = {
  name: string
  kind: string
  service: string
  count: number
  sampleTraceId: string
}

/** Traces with exactly one span, grouped by that span's name and service. */
export type SingleSpanTraceGroup = {
  name: string
  service: string
  count: number
  sampleTraceId: string
}

/** Stored count of a span name and how many of those spans are roots. */
export type SpanNameSummary = {
  name: string
  count: number
  rootCount: number
}

export type RootlessTraces = {
  total: number
  traces: TraceSummary[]
}

/** Project and range scope shared by every trace health view. */
export type TraceHealthScope = TimeRange & {
  projectId: number
  limit?: number
}

/**
 * Aggregated metrics for a group of traces sharing the same root operation.
 * Its `source` counts received root spans for rollups and stored root spans for spans.
 */
export type TraceGroupSummary = ErrorStats &
  LatencyPercentiles &
  WithSource & {
    operation: string
    service: string
    count: number
    /** status=error only: the newest trace of the group. */
    exampleTraceId?: string
    /** status=error only: the span operations that errored in the group's traces. */
    errorOperations?: ErrorOperation[]
  }

/** A span operation that errored inside a trace group. */
type ErrorOperation = {
  operation: string
  service: string
  traces: number
  exampleTraceId: string
}

/** Full trace with all spans. */
export type TraceDetail = {
  traceId: string
  spans: Span[]
  durationUs: number
  service: string
  name: string
  totalSpans: number
  truncated?: boolean
}

/** A single span within a trace. */
export type Span = {
  id: number
  projectId: number
  traceId: string
  spanId: string
  parentSpanId: string
  name: string
  service: string
  resource: string
  kind: string
  status: string
  startTimeUs: number
  durationUs: number
  attributes: string
  events: string
  ingestedAt: string
  /** Set on sampled-boring spans: the time after which cleanup may delete the span. */
  expiresAt?: string
  /** First clean trace of its (project, operation) hour; retention keeps it past the raw window. */
  durable?: boolean
  /** Calls this span stands for. Absent when the span was stored without a weight. */
  sampleWeight?: number
}

/** Dependency between services. */
export type DependencySummary = ErrorStats &
  LatencyPercentiles &
  WithSource & {
    target: string
    targetType: string
    callCount: number
  }

/** A single span execution of a database query pattern. */
export type DatabaseQuerySpan = {
  spanId: string
  traceId: string
  parentSpanId: string
  service: string
  durationUs: number
  status: string
  startTimeUs: number
  ingestedAt: string
  callerName: string
  callerService: string
  errorMessage: string
}

/** Database query pattern metrics. */
export type DatabaseQuerySummary = ErrorStats &
  LatencyPercentiles & {
    pattern: string
    operation: string
    dbSystem: string
    dbName: string
    callCount: number
    totalTimeUs: number
  }

/** A node in the service map. */
export type ServiceMapNode = ErrorStats & {
  id: string
  spanCount: number
}

/** An edge in the service map. */
export type ServiceMapEdge = ErrorStats & {
  source: string
  target: string
  targetType: string
  callCount: number
}

/** Full service map topology. */
export type ServiceMap = WithSource & {
  nodes: ServiceMapNode[]
  edges: ServiceMapEdge[]
  /** The range held more spans than the map reads; it covers only the newest. */
  truncated?: boolean
  /** Ingest time of the oldest span read, set when truncated. */
  coveredFrom?: string
}

/** Parameters for searching traces. */
export type TraceSearchParams = TimeRange & {
  service?: string
  operation?: string
  status?: string
  minDurationUs?: number
  minSpans?: number
  rootOnly?: boolean
  /** false asks for traces with no root span. */
  hasRoot?: boolean
  orphans?: boolean
  sortErrorsFirst?: boolean
  filter?: string
  projectId?: string
  excludeOperations?: string[]
  limit?: number
  offset?: number
}

export type WebVitalSummary = {
  service: string
  page: string
  metric: string
  p50Ms: number
  p95Ms: number
  samples: number
  good: number
  needsImprovement: number
  poor: number
}

export type WebVitalTimeseriesBucket = {
  bucket: string
  p50Ms: number
  p95Ms: number
  samples: number
  good: number
  needsImprovement: number
  poor: number
}
