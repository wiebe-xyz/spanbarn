import { emptyExpr, parseFilter, serializeFilter, type FilterExpr } from '../../filters/model'

export type Filters = {
  service: string
  operation: string
  status: string
  minDurationMs: string
  minSpans: string
  rootOnly: boolean
  /** '' = every trace, 'rootless' = no root span, 'orphans' = has spans with a missing parent. */
  structure: '' | 'rootless' | 'orphans'
  /** Attribute filters, the shared filter model. Kept in the URL as `filter`. */
  expr: FilterExpr
  /** Project the list is scoped to. '' lists every project. Set by links from the query page. */
  project: string
  from: string
  to: string
}

function toLocalDatetime(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export const defaultFilters = (): Filters => ({
  service: '',
  operation: '',
  status: '',
  minDurationMs: '',
  minSpans: '',
  rootOnly: true,
  structure: '',
  expr: emptyExpr(),
  project: '',
  from: toLocalDatetime(new Date(Date.now() - 3600_000)),
  to: toLocalDatetime(new Date()),
})

function structureFromParam(v: string | null): Filters['structure'] {
  return v === 'rootless' || v === 'orphans' ? v : ''
}

export function filtersFromParams(params: URLSearchParams): Filters {
  const defaults = defaultFilters()
  return {
    service: params.get('service') ?? defaults.service,
    operation: params.get('operation') ?? defaults.operation,
    status: params.get('status') ?? defaults.status,
    minDurationMs: params.get('minDurationMs') ?? defaults.minDurationMs,
    minSpans: params.get('minSpans') ?? defaults.minSpans,
    rootOnly: params.get('rootOnly') !== 'false',
    structure: structureFromParam(params.get('structure')),
    expr: parseFilter(params.get('filter')),
    project: params.get('project') ?? defaults.project,
    from: params.get('from') ?? defaults.from,
    to: params.get('to') ?? defaults.to,
  }
}

export function filtersToParams(filters: Filters): URLSearchParams {
  const params = new URLSearchParams()
  if (filters.service) params.set('service', filters.service)
  if (filters.operation) params.set('operation', filters.operation)
  if (filters.status) params.set('status', filters.status)
  if (filters.minDurationMs) params.set('minDurationMs', filters.minDurationMs)
  if (filters.minSpans) params.set('minSpans', filters.minSpans)
  if (!filters.rootOnly) params.set('rootOnly', 'false')
  if (filters.structure) params.set('structure', filters.structure)
  const expr = serializeFilter(filters.expr)
  if (expr) params.set('filter', expr)
  if (filters.project) params.set('project', filters.project)
  params.set('from', filters.from)
  params.set('to', filters.to)
  return params
}

/** The page offset kept in the URL, 0 when it is missing or not a number. */
export function offsetFromParams(params: URLSearchParams): number {
  const o = params.get('offset')
  return o ? parseInt(o, 10) || 0 : 0
}
