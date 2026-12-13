/** The span kinds the operations view filters by. The empty value is every kind. */
export const SPAN_KIND_OPTIONS: { value: string; label: string }[] = [
  { value: '', label: 'All' },
  { value: 'consumer', label: 'Consumer' },
  { value: 'server', label: 'Entry points (server)' },
  { value: 'internal', label: 'Internal' },
  { value: 'client', label: 'Outbound (client)' },
  { value: 'producer', label: 'Producer' },
]

/**
 * The kind a page starts with, from its `kind` URL param. 'all' means every kind (''). An
 * absent param is a direct or breadcrumb visit and keeps the 'server' default that surfaces
 * entry-point operations.
 */
export function parseKindParam(param: string | null): string {
  if (param === null) return 'server'
  return param === 'all' ? '' : param
}

/** The `kind` URL param for a kind. Every kind ('') is written as 'all'. */
export function kindToParam(kind: string): string {
  return kind || 'all'
}
