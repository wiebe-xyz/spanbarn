import type {
  EnvironmentSummary,
  ServiceSummary,
  OperationSummary,
  VersionSummary,
  TimeseriesBucket,
  TraceSummary,
  DependencySummary,
  ServiceMap,
  DatabaseQuerySummary,
  DatabaseQuerySpan,
  PromptSummary,
  PromptRecord,
  TimeRange,
} from './types'
import type {
  DashboardFilter,
  DashboardCounts,
  DashboardPercentiles,
  DashboardHeatmap,
  CountsGroup,
  PercentileGroup,
} from './dashboardTypes'
import { fetchCoveredList, fetchJSON } from './http'
import { qs, scopeQs } from './qs'

type PromptDetailParams = TimeRange & {
  name: string
  model?: string
  service?: string
  status?: string
  finishReason?: string
}

function dashboardQs(f: DashboardFilter, extra: Record<string, string | undefined> = {}): string {
  return scopeQs(
    f,
    ['from', 'to', 'projectId', 'service', 'name', 'status', 'minDurationUs', 'maxDurationUs'],
    { zeroless: ['projectId', 'minDurationUs', 'maxDurationUs'], extra },
  )
}

/** Service overview reads: the dashboard cards, the service and operation lists, the service map, dependencies, database queries and prompts. */
export const dashboardApi = {
  getDashboardCounts: (f: DashboardFilter, groupBy: CountsGroup, rootOnly: boolean) =>
    fetchJSON<DashboardCounts>(
      `/api/v1/dashboard/counts${dashboardQs(f, { group_by: groupBy, root_only: rootOnly ? 'true' : undefined })}`,
    ),

  getDashboardPercentiles: (f: DashboardFilter, groupBy: PercentileGroup) =>
    fetchJSON<DashboardPercentiles>(`/api/v1/dashboard/percentiles${dashboardQs(f, { group_by: groupBy })}`),

  getDashboardHeatmap: (f: DashboardFilter, rootOnly: boolean) =>
    fetchJSON<DashboardHeatmap>(
      `/api/v1/dashboard/heatmap${dashboardQs(f, { root_only: rootOnly ? 'true' : undefined })}`,
    ),

  getServices: (from: string, to: string, serverOnly = true) =>
    fetchJSON<ServiceSummary[]>(`/api/v1/services${qs({ from, to, server_only: serverOnly ? 'true' : undefined })}`),

  getEnvironments: (from: string, to: string) =>
    fetchJSON<EnvironmentSummary[]>(`/api/v1/environments${qs({ from, to })}`),

  getServiceVersions: (service: string, from: string, to: string) =>
    fetchJSON<VersionSummary[]>(
      `/api/v1/services/${encodeURIComponent(service)}/versions${qs({ from, to })}`,
    ),
  getOperations: (service: string, from: string, to: string, kind = 'server') =>
    fetchJSON<OperationSummary[]>(
      `/api/v1/services/${encodeURIComponent(service)}/operations${qs({ from, to, kind: kind || undefined })}`,
    ),

  getTimeseries: (
    service: string,
    operation: string,
    from: string,
    to: string,
    interval?: string,
  ) =>
    fetchJSON<TimeseriesBucket[]>(
      `/api/v1/services/${encodeURIComponent(service)}/operations/${encodeURIComponent(operation)}/timeseries${qs({ from, to, interval })}`,
    ),

  getDependencies: (from: string, to: string, service?: string) =>
    fetchCoveredList<DependencySummary>(`/api/v1/dependencies${qs({ from, to, service })}`),

  getDependencyTraces: (target: string, targetType: string, from: string, to: string, limit?: number) =>
    fetchJSON<TraceSummary[]>(
      `/api/v1/dependencies/traces${qs({ target, target_type: targetType, from, to, limit })}`,
    ),

  getServiceMap: (from: string, to: string) =>
    fetchJSON<ServiceMap>(`/api/v1/service-map${qs({ from, to })}`),

  getDatabaseQueries: (from: string, to: string, service?: string) =>
    fetchCoveredList<DatabaseQuerySummary>(`/api/v1/database${qs({ from, to, service })}`),

  getDatabaseQueryDetail: (from: string, to: string, pattern: string, service?: string) =>
    fetchJSON<DatabaseQuerySpan[]>(
      `/api/v1/database/detail${qs({ from, to, pattern, service })}`,
    ),

  getPrompts: (from: string, to: string, service?: string, model?: string) =>
    fetchJSON<PromptSummary[]>(
      `/api/v1/prompts${qs({ from, to, service, model })}`,
    ),

  getPromptDetail: (p: PromptDetailParams) =>
    fetchJSON<PromptRecord[]>(
      `/api/v1/prompts/detail${qs({
        from: p.from,
        to: p.to,
        name: p.name,
        model: p.model,
        service: p.service,
        status: p.status,
        finish_reason: p.finishReason,
      })}`,
    ),
}
