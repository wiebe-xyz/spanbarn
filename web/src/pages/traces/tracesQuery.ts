import { serializeFilter } from '../../filters/model'
import type { Filters } from './tracesFilters'

/** The status filter as the API takes it: 'all' and '' both mean no filter. */
export function statusParam(status: string): string | undefined {
  return status && status !== 'all' ? status : undefined
}

/** The minimum duration in microseconds as typed, undefined when the field is empty or not above zero. */
function minDurationUs(minDurationMs: string): number | undefined {
  const us = minDurationMs ? parseFloat(minDurationMs) * 1000 : 0
  return us > 0 ? us : undefined
}

function minSpansParam(minSpans: string): number | undefined {
  const spans = minSpans ? parseInt(minSpans, 10) : 0
  return spans > 0 ? spans : undefined
}

function roundedUs(us: number | undefined): number | undefined {
  return us === undefined ? undefined : Math.round(us)
}

/** The grouped search rounds first, so a value that rounds to zero sends no filter. */
function groupMinDurationUs(minDurationMs: string): number | undefined {
  const us = roundedUs(minDurationUs(minDurationMs))
  return us && us > 0 ? us : undefined
}

/** The positional arguments of `api.getTraceGroups` for the current filters. */
export function groupsQuery(filters: Filters, excludeOperations: string[]) {
  return {
    from: new Date(filters.from).toISOString(),
    to: new Date(filters.to).toISOString(),
    service: filters.service || undefined,
    status: statusParam(filters.status),
    minDurationUs: groupMinDurationUs(filters.minDurationMs),
    projectId: filters.project || undefined,
    excludeOperations,
  }
}

/** The request of `api.searchTraces` for the current filters and page. */
export function tracesQuery(filters: Filters, excludeOperations: string[], limit: number, offset: number) {
  const expr = serializeFilter(filters.expr)
  return {
    from: new Date(filters.from).toISOString(),
    to: new Date(filters.to).toISOString(),
    limit,
    offset,
    sortErrorsFirst: true,
    service: filters.service || undefined,
    operation: filters.operation || undefined,
    status: statusParam(filters.status),
    minDurationUs: roundedUs(minDurationUs(filters.minDurationMs)),
    minSpans: minSpansParam(filters.minSpans),
    rootOnly: filters.rootOnly || undefined,
    hasRoot: filters.structure === 'rootless' ? false : undefined,
    orphans: filters.structure === 'orphans' || undefined,
    filter: expr || undefined,
    projectId: filters.project || undefined,
    excludeOperations,
  }
}
