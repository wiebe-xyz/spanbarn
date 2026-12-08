import type {
  EnvironmentSummary,
  ServiceSummary,
  OperationSummary,
  VersionSummary,
  TimeseriesBucket,
  TraceSummary,
  TraceGroupSummary,
  TraceDetail,
  DependencySummary,
  ServiceMap,
  DatabaseQuerySummary,
  DatabaseQuerySpan,
  PromptSummary,
  PromptRecord,
  SavedQuery,
  Board,
  BoardSettings,
  NewPanel,
  PanelView,
  Release,
  Alert,
  HealthResponse,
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
  WebVitalSummary,
  WebVitalTimeseriesBucket,
  MetricNamesResponse,
  MetricCatalogResponse,
  MetricInsightsResponse,
  MetricSeriesResponse,
  MetricTotalsResponse,
  LogsResponse,
  LogsHistogramResponse,
  PinnedTracesResponse,
  LogsParams,
} from './types'
import type { FilterExpr } from '../filters/model'
import { withEnvironment } from '../environment'
import { markRetriedRead } from '../retriedReads'
import type {
  DashboardFilter,
  DashboardCounts,
  DashboardPercentiles,
  DashboardHeatmap,
  CountsGroup,
  PercentileGroup,
} from './dashboardTypes'

export class ApiError extends Error {
  status: number
  /** How long the server asked the client to wait before retrying. */
  retryAfterMs?: number
  /** The server's explanation of a refusal, when it sent one. */
  details?: string

  constructor(status: number, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

// scheduleSessionRefresh fires a throttled, fire-and-forget POST that lets
// the backend rotate the OIDC tokens on the session row. Read-only replicas
// serve stale sessions with an X-Session-Refresh-Due header; the POST is
// routed to the writer by the ingress method rule.
let lastSessionRefresh = 0
function scheduleSessionRefresh(): void {
  const now = Date.now()
  if (now - lastSessionRefresh < 30_000) return
  lastSessionRefresh = now
  void fetch('/api/v1/session/refresh', {
    method: 'POST',
    credentials: 'same-origin',
  }).catch(() => undefined)
}

async function fetchJSONOnce<T>(
  url: string,
  init?: RequestInit,
  onHeaders?: (headers: Headers) => void,
  retriesQueryTimeout = false,
): Promise<T> {
  const request: RequestInit = {
    headers: { 'Content-Type': 'application/json', ...init?.headers },
    credentials: 'same-origin',
    ...init,
  }
  if (retriesQueryTimeout) markRetriedRead(request)
  const res = await fetch(url, request)

  // Optional chaining: unit tests stub fetch with plain objects lacking headers.
  if (res.headers?.get('X-Session-Refresh-Due') === '1') {
    scheduleSessionRefresh()
  }

  if (res.status === 401) {
    if (!window.location.pathname.includes('/login')) {
      window.location.href = '/login'
    }
    throw new ApiError(401, 'Unauthorized')
  }

  if (!res.ok) {
    let msg = `HTTP ${res.status}`
    let details: string | undefined
    try {
      const body = await res.json()
      if (body.error) msg = body.error
      if (typeof body.details === 'string' && body.details) details = body.details
    } catch {
      // ignore parse errors
    }
    const err = new ApiError(res.status, msg)
    err.details = details
    const retryAfter = Number(res.headers?.get('Retry-After'))
    if (retryAfter > 0) err.retryAfterMs = retryAfter * 1000
    throw err
  }

  if (res.headers) onHeaders?.(res.headers)
  const text = await res.text()
  if (!text) return undefined as T
  return JSON.parse(text) as T
}

// A read that outruns the server's budget answers 503 query_timeout while the
// server keeps scanning into its cache, so a retry joins that scan or reads its
// result. The retries cover the server's 60s scan budget.
const QUERY_TIMEOUT_RETRIES = 5
const QUERY_TIMEOUT_DEFAULT_WAIT_MS = 2000

function isQueryTimeout(err: unknown): err is ApiError {
  return err instanceof ApiError && err.status === 503 && err.message === 'query_timeout'
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

export async function fetchJSON<T>(
  url: string,
  init?: RequestInit,
  onHeaders?: (headers: Headers) => void,
): Promise<T> {
  const isRead = !init?.method || init.method.toUpperCase() === 'GET'
  const target = isRead ? withEnvironment(url) : url
  for (let attempt = 0; ; attempt++) {
    const retries = isRead && attempt < QUERY_TIMEOUT_RETRIES
    try {
      return await fetchJSONOnce<T>(target, init, onHeaders, retries)
    } catch (err) {
      if (!retries || !isQueryTimeout(err) || init?.signal?.aborted) {
        throw err
      }
      await sleep(err.retryAfterMs ?? QUERY_TIMEOUT_DEFAULT_WAIT_MS)
    }
  }
}

/**
 * A list read from the range's newest spans. coveredFrom is set when the range
 * held more spans than the server reads, so the list covers only coveredFrom
 * to the range end.
 */
export interface CoveredList<T> {
  items: T[]
  coveredFrom?: string
}

async function fetchCoveredList<T>(url: string): Promise<CoveredList<T>> {
  let coveredFrom: string | undefined
  const items = await fetchJSON<T[]>(url, undefined, (h) => {
    coveredFrom = h.get('X-Spanbarn-Covered-From') ?? undefined
  })
  return { items: items ?? [], coveredFrom }
}

function qs(params: Record<string, string | number | undefined>): string {
  const entries = Object.entries(params).filter(
    ([, v]) => v !== undefined && v !== '',
  )
  if (entries.length === 0) return ''
  return '?' + entries.map(([k, v]) => `${k}=${encodeURIComponent(String(v))}`).join('&')
}

/** Appends one key=value pair per value onto a query string that qs may have started (or left empty). */
/** A helper that reads or writes one project's data refuses to run without that project, so a missing id fails loudly and never falls back to project 1. */
function requireProjectId(projectId: number, what: string): number {
  if (!Number.isInteger(projectId) || projectId <= 0) {
    throw new Error(`${what} needs a project id, got ${String(projectId)}`)
  }
  return projectId
}

function repeatedParam(base: string, key: string, values: string[] | undefined): string {
  const parts = (values ?? []).map((v) => `${key}=${encodeURIComponent(v)}`)
  if (parts.length === 0) return base
  return base + (base.includes('?') ? '&' : '?') + parts.join('&')
}

/** Encodes label[key]=value filters, joined onto an existing query string. */
function labelQuery(labels: Record<string, string> | undefined, base: string): string {
  const parts = Object.entries(labels ?? {}).map(
    ([k, v]) => `label[${encodeURIComponent(k)}]=${encodeURIComponent(v)}`,
  )
  if (parts.length === 0) return ''
  return (base.includes('?') ? '&' : '?') + parts.join('&')
}

function dashboardQs(f: DashboardFilter, extra: Record<string, string | undefined> = {}): string {
  return qs({
    from: f.from,
    to: f.to,
    project_id: f.projectId || undefined,
    service: f.service,
    name: f.name,
    status: f.status,
    min_duration_us: f.minDurationUs || undefined,
    max_duration_us: f.maxDurationUs || undefined,
    ...extra,
  })
}

function analyzeQs(p: AnalyzeParams): string {
  const q = new URLSearchParams({ project_id: String(p.projectId), from: p.from, to: p.to })
  if (p.filter) q.set('filter', p.filter)
  for (const g of p.groupBy) q.append('group_by', g)
  for (const c of p.calcs) q.append('calc', c)
  if (p.orderBy) q.set('order_by', p.orderBy)
  if (p.asc) q.set('order', 'asc')
  if (p.limit) q.set('limit', String(p.limit))
  if (p.sample) q.set('sample', String(p.sample))
  if (p.bucket) q.set('bucket', String(p.bucket))
  return '?' + q.toString()
}

function healthQs(s: TraceHealthScope): string {
  return qs({ project_id: s.projectId, from: s.from, to: s.to, limit: s.limit })
}

function attributeQs(s: AttributeScope): string {
  return qs({
    project_id: s.projectId,
    from: s.from,
    to: s.to,
    span_name: s.spanName,
    service: s.service,
    key: s.key,
    sample: s.sample,
    max_spans: s.maxSpans,
    top: s.top,
  })
}

function compareQs(s: AttributeCompareScope): string {
  return qs({
    project_id: s.projectId,
    from: s.from,
    to: s.to,
    selection: s.selection,
    baseline: s.baseline,
    sample: s.sample,
    max_spans: s.maxSpans,
    limit: s.limit,
    top: s.top,
  })
}

function heatmapQs(s: HeatmapScope): string {
  return qs({
    project_id: s.projectId,
    from: s.from,
    to: s.to,
    filter: s.filter,
    time_buckets: s.timeBuckets,
    duration_buckets: s.durationBuckets,
    max_spans: s.maxSpans,
  })
}

export const api = {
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

  /** The session check. A signed-out caller gets the 401 redirect from fetchJSON. */
  getMe: () => fetchJSON<{ display_name: string; auth_method?: string }>('/api/v1/me'),

  login: (username: string, password: string) =>
    fetchJSON<{ username: string }>('/api/v1/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),

  logout: () =>
    fetchJSON<{ status: string; logout_url?: string }>('/api/v1/logout', {
      method: 'POST',
    }),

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

  searchTraces: (params: TraceSearchParams) =>
    fetchJSON<TraceSummary[]>(
      `/api/v1/traces${repeatedParam(qs({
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
      }), 'exclude_operation', params.excludeOperations)}`,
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
      `/api/v1/traces/groups${repeatedParam(
        qs({ from, to, service, status, min_duration_us: minDurationUs, project_id: projectId || undefined }),
        'exclude_operation',
        excludeOperations,
      )}`,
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

  getPromptDetail: (from: string, to: string, name: string, model?: string, service?: string, status?: string, finishReason?: string) =>
    fetchJSON<PromptRecord[]>(
      `/api/v1/prompts/detail${qs({ from, to, name, model, service, status, finish_reason: finishReason })}`,
    ),

  getSavedQueries: (projectId: number) =>
    fetchJSON<SavedQuery[]>(`/api/v1/saved-queries${qs({ project_id: requireProjectId(projectId, 'saved queries') })}`),

  createSavedQuery: (query: { projectId: number; name: string; filters?: FilterExpr }) =>
    fetchJSON<{ id: number }>('/api/v1/saved-queries', {
      method: 'POST',
      body: JSON.stringify({ ...query, projectId: requireProjectId(query.projectId, 'saving a query') }),
    }),

  deleteSavedQuery: (id: number) =>
    fetchJSON<{ status: string }>(`/api/v1/saved-queries/${id}`, { method: 'DELETE' }),

  listBoards: (projectId: number) =>
    fetchJSON<Board[]>(`/api/v1/boards${qs({ project_id: projectId })}`),

  getBoard: (id: number) => fetchJSON<Board>(`/api/v1/boards/${id}`),

  createBoard: (projectId: number, name: string, timeRange = '24h', refreshSeconds = 0) =>
    fetchJSON<{ id: number }>('/api/v1/boards', {
      method: 'POST',
      body: JSON.stringify({ projectId, name, timeRange, refreshSeconds }),
    }),

  updateBoard: (id: number, settings: BoardSettings) =>
    fetchJSON<{ status: string }>(`/api/v1/boards/${id}`, { method: 'PUT', body: JSON.stringify(settings) }),

  deleteBoard: (id: number) => fetchJSON<{ status: string }>(`/api/v1/boards/${id}`, { method: 'DELETE' }),

  addPanel: (boardId: number, panel: NewPanel) =>
    fetchJSON<{ id: number }>(`/api/v1/boards/${boardId}/panels`, { method: 'POST', body: JSON.stringify(panel) }),

  updatePanel: (boardId: number, panelId: number, title: string, view: PanelView) =>
    fetchJSON<{ status: string }>(`/api/v1/boards/${boardId}/panels/${panelId}`, {
      method: 'PUT',
      body: JSON.stringify({ title, view }),
    }),

  deletePanel: (boardId: number, panelId: number) =>
    fetchJSON<{ status: string }>(`/api/v1/boards/${boardId}/panels/${panelId}`, { method: 'DELETE' }),

  reorderPanels: (boardId: number, panelIds: number[]) =>
    fetchJSON<{ status: string }>(`/api/v1/boards/${boardId}/panels/order`, {
      method: 'PUT',
      body: JSON.stringify({ panelIds }),
    }),

  listReleases: (projectId: number, from: string, to: string) =>
    fetchJSON<Release[]>(`/api/v1/releases${qs({ project_id: projectId, from, to })}`),

  createRelease: (projectId: number, version: string) =>
    fetchJSON<{ id: number }>('/api/v1/releases', { method: 'POST', body: JSON.stringify({ projectId, version }) }),

  getWebVitals: (from: string, to: string, service?: string) =>
    fetchJSON<WebVitalSummary[]>(`/api/v1/web-vitals${qs({ from, to, service })}`),

  getWebVitalsTimeseries: (page: string, metric: string, from: string, to: string, interval?: string, service?: string) =>
    fetchJSON<WebVitalTimeseriesBucket[]>(`/api/v1/web-vitals/timeseries${qs({ page, metric, from, to, interval, service })}`),

  getHealth: () => fetchJSON<HealthResponse>('/api/v1/health'),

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

  listAlerts: (projectId = 0) =>
    fetchJSON<Alert[]>(`/api/v1/alerts${qs({ project_id: projectId || undefined })}`),

  listProjects: () =>
    fetchJSON<{ id: number; slug: string; name: string; status: string }[]>('/api/v1/projects'),

  createAlert: (alert: Omit<Alert, 'id' | 'createdAt' | 'lastTriggeredAt'>) =>
    fetchJSON<Alert>('/api/v1/alerts', {
      method: 'POST',
      body: JSON.stringify(alert),
    }),

  updateAlert: (id: number, alert: Omit<Alert, 'id' | 'createdAt' | 'lastTriggeredAt'>) =>
    fetchJSON<{ status: string }>(`/api/v1/alerts/${id}`, {
      method: 'PUT',
      body: JSON.stringify(alert),
    }),

  deleteAlert: (id: number) =>
    fetchJSON<{ status: string }>(`/api/v1/alerts/${id}`, { method: 'DELETE' }),

  getMetricNames: (from: string, to: string, projectId = 0) =>
    fetchJSON<MetricNamesResponse>(`/api/v1/metrics/names${qs({ from, to, project_id: projectId || undefined })}`),

  getMetricCatalog: (from: string, to: string, projectId = 0) =>
    fetchJSON<MetricCatalogResponse>(`/api/v1/metrics/catalog${qs({ from, to, project_id: projectId || undefined })}`),

  getMetricInsights: (from: string, to: string, projectId = 0) =>
    fetchJSON<MetricInsightsResponse>(`/api/v1/metrics/insights${qs({ from, to, project_id: projectId || undefined })}`),

  getMetricSeries: (
    name: string,
    from: string,
    to: string,
    labels?: Record<string, string>,
    limit?: number,
    projectId = 0,
    groupBy?: string[],
  ) => {
    const params: Record<string, string | number | undefined> = {
      name,
      from,
      to,
      limit,
      project_id: projectId || undefined,
      group_by: groupBy && groupBy.length > 0 ? groupBy.join(',') : undefined,
    }
    let query = qs(params)
    if (labels && Object.keys(labels).length > 0) {
      const labelParts = Object.entries(labels)
        .map(([k, v]) => `label[${encodeURIComponent(k)}]=${encodeURIComponent(v)}`)
        .join('&')
      query = query ? `${query}&${labelParts}` : `?${labelParts}`
    }
    return fetchJSON<MetricSeriesResponse>(`/api/v1/metrics/series${query}`)
  },

  getMetricTotals: (
    name: string,
    from: string,
    to: string,
    groupBy: string[],
    projectId = 0,
    labels?: Record<string, string>,
  ) => {
    let query = qs({
      name,
      from,
      to,
      project_id: projectId || undefined,
      group_by: groupBy.length > 0 ? groupBy.join(',') : undefined,
    })
    query += labelQuery(labels, query)
    return fetchJSON<MetricTotalsResponse>(`/api/v1/metrics/totals${query}`)
  },

  getLogs: (params: LogsParams) => {
    const base = qs({
      project_id: params.projectId || undefined,
      trace_id: params.traceId,
      span_id: params.spanId,
      severity: params.severity,
      service: params.service,
      search: params.search,
      from: params.from,
      to: params.to,
      limit: params.limit,
      offset: params.offset,
      order: params.order === 'asc' ? 'asc' : undefined,
    })
    return fetchJSON<LogsResponse>(`/api/v1/logs${base}${labelQuery(params.labels, base)}`)
  },

  getLogsHistogram: (params: Pick<LogsParams, 'from' | 'to' | 'severity' | 'service' | 'search' | 'projectId'>) =>
    fetchJSON<LogsHistogramResponse>(
      `/api/v1/logs/histogram${qs({
        project_id: params.projectId || undefined,
        severity: params.severity,
        service: params.service,
        search: params.search,
        from: params.from,
        to: params.to,
      })}`,
    ),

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
