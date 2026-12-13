/** How a metric series should be rendered (mirrors metrics.RenderKind). */
type MetricRender = 'line' | 'rate' | 'percentile'

/** A render-ready point. Which fields are set depends on the render kind:
 * value for line/rate, p50/p95/p99 for percentile. */
type MetricPoint = {
  t: number
  value: number
  count: number
  p50?: number
  p95?: number
  p99?: number
}

/** One line in a chart: a label set plus its derived points. */
export type MetricSeries = {
  labels: Record<string, string>
  points: MetricPoint[]
  /**
   * The counter's stored values fall and climb back: pods sharing one label set
   * because they send no service.instance.id, or a non-monotonic sum. The rate
   * is an estimate until the producer sets the attribute.
   */
  shared_series?: boolean
}

/** Response from GET /api/v1/metrics/names */
export type MetricNamesResponse = {
  names: string[]
}

/** One metric in the catalog, with its type, unit and distinct-series count. */
type MetricCatalogEntry = {
  name: string
  type: string
  unit: string
  series: number
}

/** Metrics grouped by semantic prefix (http, db, system, …). */
export type MetricCatalogGroup = {
  name: string
  metrics: MetricCatalogEntry[]
}

/** Response from GET /api/v1/metrics/catalog */
export type MetricCatalogResponse = {
  groups: MetricCatalogGroup[]
}

/** A notable change in a metric series. */
export type MetricInsight = {
  metric: string
  labels: Record<string, string>
  kind: 'spike' | 'drop' | 'regression' | 'new_series'
  render: MetricRender
  baseline: number
  recent: number
  changePct: number
}

/** Response from GET /api/v1/metrics/insights */
export type MetricInsightsResponse = {
  insights: MetricInsight[]
}

/** Response from GET /api/v1/metrics/series */
export type MetricSeriesResponse = {
  name: string
  type: string
  unit: string
  render: MetricRender
  series: MetricSeries[]
  /**
   * Resolution the answer was served at, in seconds: 0 for raw data points,
   * otherwise the rollup tier's bucket width (300, 3600, 86400, 604800, or a
   * month). Long ranges are answered from coarser buckets.
   */
  step_seconds: number
}

/** One group of a counter's summed growth, from GET /api/v1/metrics/totals. */
export type MetricTotal = {
  labels: Record<string, string>
  total: number
  /** The group holds a series with `MetricSeries.shared_series` set. */
  shared_series?: boolean
}

/** Response from GET /api/v1/metrics/totals */
export type MetricTotalsResponse = {
  name: string
  type: string
  unit: string
  groups: MetricTotal[]
}
