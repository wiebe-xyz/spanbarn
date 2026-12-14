import type {
  TimeRange,
  WebVitalSummary,
  WebVitalTimeseriesBucket,
  MetricNamesResponse,
  MetricCatalogResponse,
  MetricInsightsResponse,
  MetricSeriesResponse,
  MetricTotalsResponse,
} from './types'
import { fetchJSON } from './http'
import { labelParams, qs } from './qs'

type MetricSeriesParams = TimeRange & {
  name: string
  labels?: Record<string, string>
  limit?: number
  /** 0 or unset sends no project_id. */
  projectId?: number
  groupBy?: string[]
}

/** Metric catalog and series reads, and the web vitals. */
export const metricsApi = {
  getWebVitals: (from: string, to: string, service?: string) =>
    fetchJSON<WebVitalSummary[]>(`/api/v1/web-vitals${qs({ from, to, service })}`),

  getWebVitalsTimeseries: (page: string, metric: string, from: string, to: string, interval?: string, service?: string) =>
    fetchJSON<WebVitalTimeseriesBucket[]>(`/api/v1/web-vitals/timeseries${qs({ page, metric, from, to, interval, service })}`),


  getMetricNames: (from: string, to: string, projectId = 0) =>
    fetchJSON<MetricNamesResponse>(`/api/v1/metrics/names${qs({ from, to, project_id: projectId || undefined })}`),

  getMetricCatalog: (from: string, to: string, projectId = 0) =>
    fetchJSON<MetricCatalogResponse>(`/api/v1/metrics/catalog${qs({ from, to, project_id: projectId || undefined })}`),

  getMetricInsights: (from: string, to: string, projectId = 0) =>
    fetchJSON<MetricInsightsResponse>(`/api/v1/metrics/insights${qs({ from, to, project_id: projectId || undefined })}`),

  getMetricSeries: (p: MetricSeriesParams) =>
    fetchJSON<MetricSeriesResponse>(
      `/api/v1/metrics/series${qs({
        name: p.name,
        from: p.from,
        to: p.to,
        limit: p.limit,
        project_id: p.projectId || undefined,
        group_by: p.groupBy && p.groupBy.length > 0 ? p.groupBy.join(',') : undefined,
        ...labelParams(p.labels),
      })}`,
    ),

  getMetricTotals: (
    name: string,
    from: string,
    to: string,
    groupBy: string[],
    projectId = 0,
    labels?: Record<string, string>,
  ) =>
    fetchJSON<MetricTotalsResponse>(
      `/api/v1/metrics/totals${qs({
        name,
        from,
        to,
        project_id: projectId || undefined,
        group_by: groupBy.length > 0 ? groupBy.join(',') : undefined,
        ...labelParams(labels),
      })}`,
    ),

}
