import type { ReactElement } from 'react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { Ban } from 'lucide-react'
import type { SavedQuery, TraceSummary, TraceGroupSummary } from '../api/types'
import { api } from '../api/client'
import { SourceLabel } from '../components/SourceLabel'
import { TraceStructureBadges } from '../components/TraceStructureBadges'
import { FilterBuilder } from '../components/filter/FilterBuilder'
import { compareUrl } from '../filters/compareLink'
import {
  andWith,
  describeFilter,
  emptyExpr,
  fieldConditions,
  hasFilters,
  parseFilter,
  serializeFilter,
  type FilterExpr,
} from '../filters/model'
import {
  durationColor,
  formatDuration,
  statusColor,
  truncateId,
} from '../traces/spanTree'
import { sortAlpha } from '../utils/sortAlpha'

const PAGE_SIZE = 50

type Filters = {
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

const defaultFilters = (): Filters => ({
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

function filtersFromParams(params: URLSearchParams): Filters {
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

function filtersToParams(filters: Filters): URLSearchParams {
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

export function TracesPage(): ReactElement {
  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const [filters, setFilters] = useState<Filters>(() => filtersFromParams(searchParams))

  // View mode: 'grouped' = per-operation aggregate, 'detail' = individual traces for one operation
  const [viewMode, setViewMode] = useState<'grouped' | 'detail'>(() =>
    searchParams.get('operation') || searchParams.get('structure') || searchParams.get('filter') ? 'detail' : 'grouped',
  )
  const [groups, setGroups] = useState<TraceGroupSummary[]>([])
  const [traces, setTraces] = useState<TraceSummary[]>([])
  const [services, setServices] = useState<string[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [offset, setOffset] = useState(() => {
    const o = searchParams.get('offset')
    return o ? parseInt(o, 10) || 0 : 0
  })
  const [savedQueries, setSavedQueries] = useState<SavedQuery[]>([])
  const [savingQuery, setSavingQuery] = useState(false)
  const [projectId, setProjectId] = useState(0)
  const filtersProject = filters.project

  type Exclusion = { id: number; operation: string }
  const [exclusions, setExclusions] = useState<Exclusion[]>([])
  // The first detail fetch waits for the saved exclusions so it carries them
  // and the offset from the URL; a later change re-searches from page 1.
  const [exclusionsReady, setExclusionsReady] = useState(false)
  const initialLoadDone = useRef(false)
  const exclusionsSearched = useRef<Exclusion[] | null>(null)
  // Only the newest search may write results, so a slow older response cannot
  // replace a newer one.
  const groupsSeq = useRef(0)
  const tracesSeq = useRef(0)

  const loadExclusions = useCallback(async (forProject: number) => {
    try {
      const data = await api.listTraceExclusions(forProject)
      setExclusions(data ?? [])
    } catch { /* ignore */ } finally {
      setExclusionsReady(true)
    }
  }, [])

  const excludeOp = async (op: string) => {
    if (exclusions.some((e) => e.operation === op)) return
    try {
      const { id } = await api.createTraceExclusion(op, projectId)
      setExclusions((prev) => [...prev, { id, operation: op }])
    } catch { /* ignore */ }
  }

  const unexcludeOp = async (id: number) => {
    try {
      await api.deleteTraceExclusion(id)
      setExclusions((prev) => prev.filter((e) => e.id !== id))
    } catch { /* ignore */ }
  }

  useEffect(() => {
    // Saved queries and exclusions belong to one project, so they load once the
    // project is known. Without a project the page loads with none of them.
    api.listProjects().then((p) => {
      const id = Number(filtersProject) || (p?.[0]?.id ?? 0)
      setProjectId(id)
      if (id <= 0) {
        setExclusionsReady(true)
        return
      }
      api.getSavedQueries(id).then(setSavedQueries).catch(() => {})
      void loadExclusions(id)
    }).catch(() => setExclusionsReady(true))
  }, [loadExclusions, filtersProject])

  // Fetch services for dropdown
  useEffect(() => {
    api.getServices(new Date(filters.from).toISOString(), new Date(filters.to).toISOString(), false)
      .then((data) => {
        setServices((data ?? []).map((d) => d.service))
      })
      .catch(() => { /* ignore */ })
  }, [filters.from, filters.to])

  const searchGroups = useCallback(async () => {
    const seq = ++groupsSeq.current
    setLoading(true)
    setError(null)
    try {
      const minDurUs = filters.minDurationMs ? Math.round(parseFloat(filters.minDurationMs) * 1000) : undefined
      const data = await api.getTraceGroups(
        new Date(filters.from).toISOString(),
        new Date(filters.to).toISOString(),
        filters.service || undefined,
        filters.status && filters.status !== 'all' ? filters.status : undefined,
        minDurUs && minDurUs > 0 ? minDurUs : undefined,
        filters.project || undefined,
        exclusions.map((e) => e.operation),
      )
      if (seq !== groupsSeq.current) return
      setGroups(data ?? [])
      const urlParams = filtersToParams(filters)
      setSearchParams(urlParams, { replace: true })
    } catch (err) {
      if (seq !== groupsSeq.current) return
      setError(err instanceof Error ? err.message : 'Search failed')
      setGroups([])
    } finally {
      if (seq === groupsSeq.current) setLoading(false)
    }
  }, [filters, exclusions, setSearchParams])

  const searchTraces = useCallback(
    async (newOffset: number = 0) => {
      const seq = ++tracesSeq.current
      setLoading(true)
      setError(null)
      try {
        const us = filters.minDurationMs ? parseFloat(filters.minDurationMs) * 1000 : 0
        const spans = filters.minSpans ? parseInt(filters.minSpans, 10) : 0
        const expr = serializeFilter(filters.expr)
        const data = await api.searchTraces({
          from: new Date(filters.from).toISOString(),
          to: new Date(filters.to).toISOString(),
          limit: PAGE_SIZE,
          offset: newOffset,
          sortErrorsFirst: true,
          service: filters.service || undefined,
          operation: filters.operation || undefined,
          status: filters.status && filters.status !== 'all' ? filters.status : undefined,
          minDurationUs: us > 0 ? Math.round(us) : undefined,
          minSpans: spans > 0 ? spans : undefined,
          rootOnly: filters.rootOnly || undefined,
          hasRoot: filters.structure === 'rootless' ? false : undefined,
          orphans: filters.structure === 'orphans' || undefined,
          filter: expr || undefined,
          projectId: filters.project || undefined,
          excludeOperations: exclusions.map((e) => e.operation),
        })
        if (seq !== tracesSeq.current) return
        setTraces(data)
        setOffset(newOffset)

        const urlParams = filtersToParams(filters)
        if (newOffset > 0) urlParams.set('offset', String(newOffset))
        setSearchParams(urlParams, { replace: true })
      } catch (err) {
        if (seq !== tracesSeq.current) return
        setError(err instanceof Error ? err.message : 'Search failed')
        setTraces([])
      } finally {
        if (seq === tracesSeq.current) setLoading(false)
      }
    },
    [filters, exclusions, setSearchParams],
  )

  const openOperationDetail = (operation: string, service: string) => {
    setFilters((prev) => ({ ...prev, operation, service }))
    setViewMode('detail')
  }

  const backToGroups = () => {
    setFilters((prev) => ({ ...prev, operation: '', structure: '' }))
    setViewMode('grouped')
  }

  // Initial load. Grouped mode fetches at once. Detail mode waits for the saved
  // exclusions, so one fetch carries both them and the offset from the URL.
  useEffect(() => {
    if (initialLoadDone.current) return
    if (!exclusionsReady) return
    initialLoadDone.current = true
    exclusionsSearched.current = exclusions
    if (viewMode === 'grouped') {
      void searchGroups() // eslint-disable-line react-hooks/set-state-in-effect -- data fetching is a valid effect pattern
      return
    }
    void searchTraces(offset)
  }, [exclusionsReady]) // eslint-disable-line react-hooks/exhaustive-deps

  // When viewMode switches to 'detail' (after clicking a group row), fetch traces
  useEffect(() => {
    if (viewMode === 'detail' && initialLoadDone.current) {
      exclusionsSearched.current = exclusions
      void searchTraces(0) // eslint-disable-line react-hooks/set-state-in-effect -- data fetching is a valid effect pattern
    }
  }, [viewMode]) // eslint-disable-line react-hooks/exhaustive-deps

  // Re-search when exclusions change: the grouped table or the trace list from page 1.
  useEffect(() => {
    if (!initialLoadDone.current) return
    if (exclusionsSearched.current === exclusions) return
    exclusionsSearched.current = exclusions
    if (viewMode === 'grouped') {
      void searchGroups() // eslint-disable-line react-hooks/set-state-in-effect -- data fetching is a valid effect pattern
      return
    }
    void searchTraces(0) // eslint-disable-line react-hooks/set-state-in-effect -- data fetching is a valid effect pattern
  }, [exclusions]) // eslint-disable-line react-hooks/exhaustive-deps

  const updateFilter = (key: keyof Filters, value: string | boolean) => {
    setFilters((prev) => ({ ...prev, [key]: value }))
  }

  const handleSearch = () => {
    // The grouped view aggregates root spans. Attribute filters apply to the trace list.
    if (viewMode === 'grouped' && hasFilters(filters.expr)) {
      setViewMode('detail')
    } else if (viewMode === 'grouped') {
      void searchGroups()
    } else {
      void searchTraces(0)
    }
  }

  const savedExpr = andWith(fieldConditions(filters), filters.expr)
  const canSave = savedExpr.filters.length > 0

  const saveCurrentQuery = async () => {
    if (!canSave) return
    const name = describeFilter(savedExpr).slice(0, 80) || 'Unnamed query'
    setSavingQuery(true)
    try {
      await api.createSavedQuery({ projectId, name, filters: savedExpr })
      const updated = await api.getSavedQueries(projectId)
      setSavedQueries(updated)
    } catch {
      // ignore
    } finally {
      setSavingQuery(false)
    }
  }

  const applySavedQuery = (q: SavedQuery) => {
    // Saved queries hold one expression. The fixed fields move into it.
    setFilters((prev) => ({
      ...prev,
      service: '',
      operation: '',
      status: '',
      minDurationMs: '',
      expr: parseFilter(q.filters),
    }))
  }

  const deleteSavedQuery = async (id: number) => {
    try {
      await api.deleteSavedQuery(id)
      setSavedQueries((prev) => prev.filter((q) => q.id !== id))
    } catch { /* ignore */ }
  }

  return (
    <div style={{ padding: 24 }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 12, marginBottom: 16 }}>
        {viewMode === 'detail' && (
          <button onClick={backToGroups} style={{ ...buttonStyle, background: 'transparent', border: '1px solid #374151', padding: '4px 12px' }}>
            ← Back
          </button>
        )}
        <h1 style={{ fontSize: 20, fontWeight: 600, margin: 0 }}>
          {viewMode === 'detail' ? `Traces — ${filters.operation || 'filtered'}` : 'Traces'}
        </h1>
      </div>

      {/* Filters */}
      <div style={{ marginBottom: 16 }}>
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(auto-fill, minmax(160px, 1fr))',
            gap: 12,
            marginBottom: 12,
          }}
        >
          <label style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <span style={{ fontSize: 12, color: '#9ca3af' }}>Service</span>
            <select
              value={filters.service}
              onChange={(e) => updateFilter('service', e.target.value)}
              style={inputStyle}
            >
              <option value="">All services</option>
              {sortAlpha(services).map((s) => (
                <option key={s} value={s}>{s}</option>
              ))}
            </select>
          </label>

          {viewMode === 'detail' && (
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
              <span style={{ fontSize: 12, color: '#9ca3af' }}>Operation</span>
              <input
                type="text"
                placeholder="e.g. GET /api/users"
                value={filters.operation}
                onChange={(e) => updateFilter('operation', e.target.value)}
                style={inputStyle}
              />
            </label>
          )}

          <label style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <span style={{ fontSize: 12, color: '#9ca3af' }}>Status</span>
            <select
              value={filters.status}
              onChange={(e) => updateFilter('status', e.target.value)}
              style={inputStyle}
            >
              <option value="">All</option>
              <option value="error">Error</option>
              <option value="ok">OK</option>
            </select>
          </label>

          <label style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <span style={{ fontSize: 12, color: '#9ca3af' }}>Min Duration (ms)</span>
            <input
              type="number"
              min="0"
              step="1"
              placeholder="0"
              value={filters.minDurationMs}
              onChange={(e) => updateFilter('minDurationMs', e.target.value)}
              style={inputStyle}
            />
          </label>

          {viewMode === 'detail' && (
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
              <span style={{ fontSize: 12, color: '#9ca3af' }}>Min Spans</span>
              <input
                type="number"
                min="0"
                step="1"
                placeholder="0"
                value={filters.minSpans}
                onChange={(e) => updateFilter('minSpans', e.target.value)}
                style={inputStyle}
              />
            </label>
          )}

          <label style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <span style={{ fontSize: 12, color: '#9ca3af' }}>From</span>
            <input
              type="datetime-local"
              value={filters.from}
              onChange={(e) => updateFilter('from', e.target.value)}
              style={inputStyle}
            />
          </label>

          <label style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <span style={{ fontSize: 12, color: '#9ca3af' }}>To</span>
            <input
              type="datetime-local"
              value={filters.to}
              onChange={(e) => updateFilter('to', e.target.value)}
              style={inputStyle}
            />
          </label>

          {viewMode === 'detail' && (
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
              <span style={{ fontSize: 12, color: '#9ca3af' }}>Structure</span>
              <select
                aria-label="Structure"
                value={filters.structure}
                onChange={(e) => updateFilter('structure', e.target.value)}
                style={inputStyle}
              >
                <option value="">All traces</option>
                <option value="orphans">Has orphan spans</option>
                <option value="rootless">No root span</option>
              </select>
            </label>
          )}

          {viewMode === 'detail' && (
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
              <span style={{ fontSize: 12, color: '#9ca3af' }}>Root traces only</span>
              <select
                value={filters.rootOnly ? 'true' : 'false'}
                onChange={(e) => updateFilter('rootOnly', e.target.value === 'true')}
                style={inputStyle}
              >
                {/* Natural order: the default first. */}
                <option value="true">Yes (default)</option>
                <option value="false">All traces</option>
              </select>
            </label>
          )}
        </div>

        <FilterBuilder
          value={filters.expr}
          onChange={(expr) => setFilters((prev) => ({ ...prev, expr }))}
          projectId={projectId}
        />

        <div style={{ display: 'flex', gap: 8 }}>
          <button onClick={handleSearch} style={buttonStyle}>
            Search
          </button>
          <button
            onClick={() => navigate('/trace-health')}
            style={{ ...buttonStyle, background: 'transparent', border: '1px solid #374151' }}
            title="Orphan spans, rootless traces, single-span traces and span names"
          >
            Trace health
          </button>
          <button
            onClick={() =>
              navigate(compareUrl({ projectId, selection: savedExpr, fromMs: new Date(filters.from).getTime() }))
            }
            disabled={!canSave}
            style={{ ...buttonStyle, background: 'transparent', border: '1px solid #374151', opacity: canSave ? 1 : 0.5 }}
            title="Rank the attributes whose values differ between these spans and all other spans"
          >
            Compare attributes
          </button>
          {viewMode === 'detail' && (
            <>
              <a
                href={api.getExportUrl(
                  new Date(filters.from).toISOString(),
                  new Date(filters.to).toISOString(),
                  filters.service || undefined,
                  filters.status && filters.status !== 'all' ? filters.status : undefined,
                )}
                download="spans.ndjson"
                style={{
                  ...buttonStyle,
                  background: 'transparent',
                  border: '1px solid #374151',
                  textDecoration: 'none',
                  display: 'inline-flex',
                  alignItems: 'center',
                }}
              >
                Export
              </a>
              <button
                onClick={saveCurrentQuery}
                disabled={savingQuery || !canSave}
                style={{
                  ...buttonStyle,
                  background: 'transparent',
                  border: '1px solid #374151',
                  opacity: canSave ? 1 : 0.4,
                  cursor: canSave ? 'pointer' : 'not-allowed',
                }}
              >
                {savingQuery ? 'Saving...' : 'Save Query'}
              </button>
            </>
          )}
        </div>
      </div>

      {/* Saved queries */}
      {viewMode === 'detail' && savedQueries.length > 0 && (
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginBottom: 12 }}>
          <span style={{ fontSize: 12, color: '#6b7280', alignSelf: 'center' }}>Saved:</span>
          {savedQueries.map((q) => (
            <span
              key={q.id}
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 6,
                background: '#1f2937',
                border: '1px solid #374151',
                borderRadius: 16,
                padding: '3px 10px',
                fontSize: 12,
                color: '#d1d5db',
                cursor: 'pointer',
              }}
            >
              <span onClick={() => applySavedQuery(q)}>{q.name}</span>
              <span
                onClick={() => deleteSavedQuery(q.id)}
                style={{ color: '#6b7280', fontSize: 14, lineHeight: 1 }}
                title="Delete"
              >
                &times;
              </span>
            </span>
          ))}
        </div>
      )}

      {/* Error */}
      {error && (
        <div
          style={{
            padding: '8px 12px',
            background: 'rgba(239,68,68,0.1)',
            border: '1px solid #ef4444',
            borderRadius: 6,
            color: '#ef4444',
            marginBottom: 12,
            fontSize: 13,
          }}
        >
          {error}
        </div>
      )}

      {/* Exclusion chips */}
      {exclusions.length > 0 && (
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginBottom: 12, alignItems: 'center' }}>
          <span style={{ fontSize: 12, color: '#6b7280' }}>Excluding:</span>
          {exclusions.map((e) => (
            <span
              key={e.id}
              style={{
                display: 'inline-flex', alignItems: 'center', gap: 5,
                background: 'rgba(239,68,68,0.1)', border: '1px solid rgba(239,68,68,0.3)',
                borderRadius: 12, padding: '2px 8px', fontSize: 12, color: '#fca5a5',
              }}
            >
              {e.operation}
              <span
                onClick={() => unexcludeOp(e.id)}
                style={{ cursor: 'pointer', color: '#f87171', fontSize: 14, lineHeight: 1 }}
                title="Remove exclusion"
              >
                &times;
              </span>
            </span>
          ))}
        </div>
      )}

      {/* Grouped view */}
      {viewMode === 'grouped' && (
        <div style={{ overflowX: 'auto' }}>
          <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 13 }}>
            <thead>
              <tr style={{ borderBottom: '1px solid #374151' }}>
                <th style={thStyle}>Operation</th>
                <th style={thStyle}>Service</th>
                <th style={thStyle}>
                  Count <SourceLabel source={groups[0]?.source} />
                </th>
                <th style={thStyle}>Errors</th>
                <th style={thStyle}>Error Rate</th>
                <th style={thStyle}>P50</th>
                <th style={thStyle}>P95</th>
                <th style={thStyle}>P99</th>
              </tr>
            </thead>
            <tbody>
              {loading && (
                <tr>
                  <td colSpan={8} style={{ ...tdStyle, textAlign: 'center', color: '#9ca3af' }}>
                    Loading...
                  </td>
                </tr>
              )}
              {!loading && groups.length === 0 && (
                <tr>
                  <td colSpan={8} style={{ ...tdStyle, textAlign: 'center', color: '#6b7280' }}>
                    No traces found
                  </td>
                </tr>
              )}
              {!loading && groups.map((g) => {
                const hasErrors = g.errorCount > 0
                return (
                  <tr
                    key={`${g.service}:${g.operation}`}
                    onClick={() => openOperationDetail(g.operation, g.service)}
                    style={{
                      cursor: 'pointer',
                      borderBottom: '1px solid #1f2937',
                      borderLeft: hasErrors ? '3px solid #ef4444' : '3px solid transparent',
                    }}
                  >
                    <td style={tdStyle}>
                      <span
                        title={`Click to see individual traces for "${g.operation}"`}
                        style={{ display: 'flex', alignItems: 'center', gap: 6 }}
                      >
                        {g.operation}
                        <span
                          onClick={(e) => { e.stopPropagation(); void excludeOp(g.operation) }}
                          title={`Exclude "${g.operation}" from results`}
                          style={{ color: '#4b5563', cursor: 'pointer', flexShrink: 0, lineHeight: 1, display: 'flex' }}
                          onMouseEnter={(e) => { (e.currentTarget as HTMLElement).style.color = '#ef4444' }}
                          onMouseLeave={(e) => { (e.currentTarget as HTMLElement).style.color = '#4b5563' }}
                        >
                          <Ban size={12} />
                        </span>
                      </span>
                    </td>
                    <td style={{ ...tdStyle, color: '#9ca3af' }}>{g.service}</td>
                    <td style={tdStyle}>{g.count.toLocaleString()}</td>
                    <td style={{ ...tdStyle, color: hasErrors ? '#ef4444' : '#6b7280' }}>
                      {g.errorCount.toLocaleString()}
                    </td>
                    <td style={{ ...tdStyle, color: hasErrors ? '#ef4444' : '#6b7280' }}>
                      {(g.errorRate * 100).toFixed(1)}%
                    </td>
                    <td style={{ ...tdStyle, color: durationColor(g.p50Us) }}>{formatDuration(g.p50Us)}</td>
                    <td style={{ ...tdStyle, color: durationColor(g.p95Us) }}>{formatDuration(g.p95Us)}</td>
                    <td style={{ ...tdStyle, color: durationColor(g.p99Us) }}>{formatDuration(g.p99Us)}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      {/* Detail view */}
      {viewMode === 'detail' && (
        <>
          <div style={{ overflowX: 'auto' }}>
            <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 13 }}>
              <thead>
                <tr style={{ borderBottom: '1px solid #374151' }}>
                  <th style={thStyle}>Trace ID</th>
                  <th style={thStyle}>Root Span</th>
                  <th style={thStyle}>Service</th>
                  <th style={thStyle}>Model</th>
                  <th style={thStyle}>Duration</th>
                  <th style={thStyle}>Spans</th>
                  <th style={thStyle}>Status</th>
                  <th style={thStyle}>Time</th>
                </tr>
              </thead>
              <tbody>
                {loading && (
                  <tr>
                    <td colSpan={8} style={{ ...tdStyle, textAlign: 'center', color: '#9ca3af' }}>
                      Loading...
                    </td>
                  </tr>
                )}
                {!loading && traces.length === 0 && (
                  <tr>
                    <td colSpan={8} style={{ ...tdStyle, textAlign: 'center', color: '#6b7280' }}>
                      No traces found
                    </td>
                  </tr>
                )}
                {!loading && traces.map((trace) => (
                  <tr
                    key={trace.traceId}
                    onClick={() => { if (trace.spansAvailable !== false) navigate(`/traces/${trace.traceId}`) }}
                    style={{
                      cursor: trace.spansAvailable === false ? 'default' : 'pointer',
                      borderBottom: '1px solid #1f2937',
                      borderLeft: trace.status === 'error'
                        ? '3px solid #ef4444'
                        : trace.durationUs > 2_000_000
                          ? '3px solid #f97316'
                          : '3px solid transparent',
                    }}
                  >
                    <td style={tdStyle}>
                      <code style={{ fontSize: 12 }}>{truncateId(trace.traceId)}</code>
                    </td>
                    <td style={{ ...tdStyle, display: 'flex', alignItems: 'center', gap: 6 }}>
                      {trace.rootSpanName ? (
                        <>
                          <span>{trace.rootSpanName}</span>
                          <span
                            onClick={(e) => { e.stopPropagation(); void excludeOp(trace.rootSpanName) }}
                            title={`Exclude "${trace.rootSpanName}" from results`}
                            style={{ color: '#4b5563', cursor: 'pointer', flexShrink: 0, lineHeight: 1, display: 'flex' }}
                            onMouseEnter={(e) => { (e.currentTarget as HTMLElement).style.color = '#ef4444' }}
                            onMouseLeave={(e) => { (e.currentTarget as HTMLElement).style.color = '#4b5563' }}
                          >
                            <Ban size={12} />
                          </span>
                        </>
                      ) : (
                        <span style={{ color: '#6b7280' }}>—</span>
                      )}
                      <TraceStructureBadges trace={trace} />
                    </td>
                    <td style={tdStyle}>{trace.rootService}</td>
                    <td style={{ ...tdStyle, color: '#d1d5db', fontSize: 12 }}>
                      {trace.rootModel ? (
                        <span style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
                          <code style={{ fontSize: 11 }}>{trace.rootModel}</code>
                          {trace.promptCount != null && trace.promptCount > 1 && (
                            <span style={{ color: '#6b7280', fontSize: 11 }}>×{trace.promptCount}</span>
                          )}
                        </span>
                      ) : '—'}
                    </td>
                    <td style={{ ...tdStyle, color: durationColor(trace.durationUs) }}>
                      {formatDuration(trace.durationUs)}
                    </td>
                    <td style={tdStyle}>{trace.spanCount}</td>
                    <td style={tdStyle}>
                      <span style={{ color: statusColor(trace.status), fontWeight: 500 }}>
                        {trace.status}
                      </span>
                    </td>
                    <td style={{ ...tdStyle, color: '#9ca3af', fontSize: 12 }}>
                      {new Date(trace.startTime).toLocaleString()}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          {/* Pagination */}
          {traces.length > 0 && (
            <div
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
                marginTop: 12,
                fontSize: 13,
              }}
            >
              <button
                onClick={() => searchTraces(Math.max(0, offset - PAGE_SIZE))}
                disabled={offset === 0}
                style={{
                  ...buttonStyle,
                  opacity: offset === 0 ? 0.5 : 1,
                  cursor: offset === 0 ? 'not-allowed' : 'pointer',
                }}
              >
                Previous
              </button>
              <span style={{ color: '#9ca3af' }}>
                Showing {offset + 1}{traces.length > 0 ? ` - ${offset + traces.length}` : ''}
              </span>
              <button
                onClick={() => searchTraces(offset + PAGE_SIZE)}
                disabled={traces.length < PAGE_SIZE}
                style={{
                  ...buttonStyle,
                  opacity: traces.length < PAGE_SIZE ? 0.5 : 1,
                  cursor: traces.length < PAGE_SIZE ? 'not-allowed' : 'pointer',
                }}
              >
                Next
              </button>
            </div>
          )}
        </>
      )}
    </div>
  )
}

const inputStyle: React.CSSProperties = {
  background: '#1f2937',
  border: '1px solid #374151',
  borderRadius: 6,
  padding: '6px 10px',
  color: '#e5e7eb',
  fontSize: 13,
  outline: 'none',
}

const buttonStyle: React.CSSProperties = {
  background: '#3b82f6',
  border: 'none',
  borderRadius: 6,
  padding: '6px 16px',
  color: '#fff',
  fontSize: 13,
  fontWeight: 500,
  cursor: 'pointer',
}

const thStyle: React.CSSProperties = {
  textAlign: 'left',
  padding: '8px 12px',
  color: '#9ca3af',
  fontWeight: 500,
  fontSize: 11,
  textTransform: 'uppercase',
  letterSpacing: '0.05em',
}

const tdStyle: React.CSSProperties = {
  padding: '8px 12px',
  color: '#e5e7eb',
}
