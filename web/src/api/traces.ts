import type {
  TraceSummary,
  TraceGroupSummary,
  TraceDetail,
  TraceSearchParams,
  TraceHealthScope,
  AttributeDiscovery,
  AttributeScope,
  AttributeCompareScope,
  AttributeComparison,
  HeatmapScope,
  HeatmapResult,
  AnalyzeParams,
  AnalyzeResponse,
  AnalyzeSeriesResponse,
  OrphanSpanGroup,
  SingleSpanTraceGroup,
  SpanNameSummary,
  RootlessTraces,
  PinnedTracesResponse,
  SavedQuery,
} from './types'
import type { FilterExpr } from '../filters/model'
import { fetchJSON } from './http'
import { qs, requireProjectId, scopeQs } from './qs'

function analyzeQs(p: AnalyzeParams): string {
  return scopeQs(
    { ...p, calc: p.calcs, order: p.asc ? 'asc' : undefined },
    ['projectId', 'from', 'to', 'filter', 'groupBy', 'calc', 'orderBy', 'order', 'limit', 'sample', 'bucket'],
    { zeroless: ['limit', 'sample', 'bucket'] },
  )
}

function healthQs(s: TraceHealthScope): string {
  return scopeQs(s, ['projectId', 'from', 'to', 'limit'])
}

function attributeQs(s: AttributeScope): string {
  return scopeQs(s, ['projectId', 'from', 'to', 'spanName', 'service', 'key', 'sample', 'maxSpans', 'top'])
}

function compareQs(s: AttributeCompareScope): string {
  return scopeQs(s, ['projectId', 'from', 'to', 'selection', 'baseline', 'sample', 'maxSpans', 'limit', 'top'])
}

function heatmapQs(s: HeatmapScope): string {
  return scopeQs(s, ['projectId', 'from', 'to', 'filter', 'timeBuckets', 'durationBuckets', 'maxSpans'])
}

/** Trace reads and the actions on traces: search, groups, health, attributes, analyze, pins, saved queries and trace exclusions. */
export const tracesApi = {
  searchTraces: (params: TraceSearchParams) =>
    fetchJSON<TraceSummary[]>(
      `/api/v1/traces${qs({
        service: params.service,
        operation: params.operation,
        status: params.status,
        min_duration_us: params.minDurationUs,
        min_spans: params.minSpans,
        root_only: params.rootOnly ? 'true' : undefined,
        has_root: params.hasRoot === false ? 'false' : undefined,
        orphans: params.orphans ? 'true' : undefined,
        sort_errors_first: params.sortErrorsFirst ? 'true' : undefined,
        filter: params.filter,
        project_id: params.projectId,
        from: params.from,
        to: params.to,
        limit: params.limit,
        offset: params.offset,
        exclude_operation: params.excludeOperations,
      })}`,
    ),

  getTraceGroups: (
    from: string,
    to: string,
    service?: string,
    status?: string,
    minDurationUs?: number,
    projectId?: number | string,
    excludeOperations?: string[],
  ) =>
    fetchJSON<TraceGroupSummary[]>(
      `/api/v1/traces/groups${qs({
        from,
        to,
        service,
        status,
        min_duration_us: minDurationUs,
        project_id: projectId || undefined,
        exclude_operation: excludeOperations,
      })}`,
    ),

  getOrphanSpans: (s: TraceHealthScope) =>
    fetchJSON<OrphanSpanGroup[]>(`/api/v1/trace-health/orphan-spans${healthQs(s)}`),

  getRootlessTraces: (s: TraceHealthScope) =>
    fetchJSON<RootlessTraces>(`/api/v1/trace-health/rootless-traces${healthQs(s)}`),

  getSingleSpanTraces: (s: TraceHealthScope) =>
    fetchJSON<SingleSpanTraceGroup[]>(`/api/v1/trace-health/single-span-traces${healthQs(s)}`),

  getSpanNames: (s: TraceHealthScope) =>
    fetchJSON<SpanNameSummary[]>(`/api/v1/trace-health/span-names${healthQs(s)}`),

  getAttributes: (s: AttributeScope) =>
    fetchJSON<AttributeDiscovery>(`/api/v1/attributes${attributeQs(s)}`),

  getHeatmap: (s: HeatmapScope) => fetchJSON<HeatmapResult>(`/api/v1/heatmap${heatmapQs(s)}`),

  compareAttributes: (s: AttributeCompareScope) =>
    fetchJSON<AttributeComparison>(`/api/v1/attributes/compare${compareQs(s)}`),
  analyze: (p: AnalyzeParams) =>
    fetchJSON<AnalyzeResponse>(`/api/v1/analyze${analyzeQs(p)}`),

  analyzeSeries: (p: AnalyzeParams) =>
    fetchJSON<AnalyzeSeriesResponse>(`/api/v1/analyze/series${analyzeQs(p)}`),

  getTrace: (traceId: string) =>
    fetchJSON<TraceDetail>(`/api/v1/traces/${encodeURIComponent(traceId)}`),


  getSavedQueries: (projectId: number) =>
    fetchJSON<SavedQuery[]>(`/api/v1/saved-queries${qs({ project_id: requireProjectId(projectId, 'saved queries') })}`),

  createSavedQuery: (query: { projectId: number; name: string; filters?: FilterExpr }) =>
    fetchJSON<{ id: number }>('/api/v1/saved-queries', {
      method: 'POST',
      body: JSON.stringify({ ...query, projectId: requireProjectId(query.projectId, 'saving a query') }),
    }),

  deleteSavedQuery: (id: number) =>
    fetchJSON<{ status: string }>(`/api/v1/saved-queries/${id}`, { method: 'DELETE' }),

  getExportUrl: (from: string, to: string, service?: string, status?: string, limit?: number) =>
    `/api/v1/export${qs({ from, to, service, status, limit })}`,

  listTraceExclusions: (projectId: number) =>
    fetchJSON<{ id: number; projectId: number; operation: string; createdAt: string }[]>(
      `/api/v1/trace-exclusions${qs({ project_id: requireProjectId(projectId, 'trace exclusions') })}`,
    ),

  createTraceExclusion: (operation: string, projectId: number) =>
    fetchJSON<{ id: number }>('/api/v1/trace-exclusions', {
      method: 'POST',
      body: JSON.stringify({ projectId: requireProjectId(projectId, 'excluding an operation'), operation }),
    }),

  deleteTraceExclusion: (id: number) =>
    fetchJSON<{ status: string }>(`/api/v1/trace-exclusions/${id}`, { method: 'DELETE' }),

  getPinnedTraces: (projectId = 0) =>
    fetchJSON<PinnedTracesResponse>(`/api/v1/pinned-traces${qs({ project_id: projectId || undefined })}`),

  pinTrace: (traceId: string, label: string, projectId = 0) =>
    fetchJSON<void>('/api/v1/pinned-traces', {
      method: 'POST',
      body: JSON.stringify({ project_id: projectId, trace_id: traceId, label }),
    }),

  unpinTrace: (traceId: string, projectId = 0) =>
    fetchJSON<void>(`/api/v1/pinned-traces/${encodeURIComponent(traceId)}${qs({ project_id: projectId || undefined })}`, {
      method: 'DELETE',
    }),
}
