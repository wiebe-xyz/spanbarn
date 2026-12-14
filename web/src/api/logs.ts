import type { LogsResponse, LogsHistogramResponse, LogsParams } from './types'
import { fetchJSON } from './http'
import { labelParams, qs } from './qs'

/** Log record reads. */
export const logsApi = {
  getLogs: (params: LogsParams) =>
    fetchJSON<LogsResponse>(
      `/api/v1/logs${qs({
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
        ...labelParams(params.labels),
      })}`,
    ),

  getLogsHistogram: (
    params: Pick<LogsParams, 'from' | 'to' | 'severity' | 'service' | 'search' | 'projectId' | 'traceId' | 'spanId' | 'labels'>,
  ) =>
    fetchJSON<LogsHistogramResponse>(
      `/api/v1/logs/histogram${qs({
        project_id: params.projectId || undefined,
        trace_id: params.traceId,
        span_id: params.spanId,
        severity: params.severity,
        service: params.service,
        search: params.search,
        from: params.from,
        to: params.to,
        ...labelParams(params.labels),
      })}`,
    ),
}
