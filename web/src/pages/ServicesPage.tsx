import { useState, useMemo, type ReactElement } from 'react'
import { useNavigate } from 'react-router-dom'
import { TrendingUp, TrendingDown, Minus } from 'lucide-react'
import { api } from '../api/client'
import type { ServiceSummary } from '../api/types'
import { TimeRangeSelector } from '../components/TimeRangeSelector'
import { getTimeRange, RANGES } from '../utils/timeRange'
import { AutoRefresh } from '../components/AutoRefresh'
import { formatDuration, formatErrorRate, errorRateColor, formatCount } from '../utils/format'
import { useTimeRange } from '../contexts/useTimeRange'
import { SearchInput } from '../components/SearchInput'
import { SortableTable, type Column } from '../components/SortableTable'
import { SourceLabel } from '../components/SourceLabel'
import { sourceOf } from '../utils/dataSource'
import { useRangeQuery } from '../utils/useRangeQuery'
import { kindToParam } from '../utils/spanKind'
import { useSortableRows } from '../utils/useSortableRows'

const APDEX_T_US = 500_000 // 500ms default threshold

function apdexFromService(svc: ServiceSummary): number | null {
  if (svc.spanCount === 0) return null
  if (svc.p50Us <= APDEX_T_US && svc.p95Us <= APDEX_T_US * 4) return 1.0
  if (svc.p50Us <= APDEX_T_US) return 0.75
  if (svc.p50Us <= APDEX_T_US * 4) return 0.5
  return 0.25
}

function apdexColor(score: number | null): string {
  if (score === null) return 'var(--text-muted)'
  if (score >= 0.94) return '#22c55e'
  if (score >= 0.85) return '#84cc16'
  if (score >= 0.7) return '#eab308'
  if (score >= 0.5) return '#f97316'
  return '#ef4444'
}

function apdexLabel(score: number | null): string {
  if (score === null) return '-'
  if (score >= 0.94) return 'Excellent'
  if (score >= 0.85) return 'Good'
  if (score >= 0.7) return 'Fair'
  if (score >= 0.5) return 'Poor'
  return 'Unacceptable'
}

type EnrichedService = ServiceSummary & {
  throughput: number
  apdex: number | null
  p50Trend: number | null
}

type SortKey = 'service' | 'spanCount' | 'errorCount' | 'errorRate' | 'p50Us' | 'p95Us' | 'p99Us' | 'throughput' | 'apdex'

// The service name is the only column that starts ascending.
const SORT_ASC_FIRST: SortKey[] = ['service']

export function ServicesPage(): ReactElement {
  const navigate = useNavigate()
  const { range, setRange } = useTimeRange()
  const [refreshInterval, setRefreshInterval] = useState(0)
  const [search, setSearch] = useState('')
  const [serverOnly, setServerOnly] = useState(true)

  const rangeHours = useMemo(() => {
    const r = RANGES.find((r) => r.value === range)
    return r ? r.hours : 1
  }, [range])

  const { data, loading, refresh } = useRangeQuery(`${range}|${serverOnly}`, async () => {
    const { from, to } = getTimeRange(range)
    const fromDate = new Date(from)
    const toDate = new Date(to)
    const durationMs = toDate.getTime() - fromDate.getTime()
    const prevFrom = new Date(fromDate.getTime() - durationMs).toISOString()
    const prevTo = from

    const [current, prev] = await Promise.all([
      api.getServices(from, to, serverOnly),
      api.getServices(prevFrom, prevTo, serverOnly),
    ])
    return { services: current ?? [], prevServices: prev ?? [] }
  })
  const services = useMemo(() => data?.services ?? [], [data])
  const prevServices = useMemo(() => data?.prevServices ?? [], [data])

  const prevByService = useMemo(() => {
    const map = new Map<string, ServiceSummary>()
    for (const s of prevServices) map.set(s.service, s)
    return map
  }, [prevServices])

  const enrichedServices: EnrichedService[] = useMemo(() => {
    const durationSec = rangeHours * 3600
    return services.map((svc) => {
      const prev = prevByService.get(svc.service)
      let p50Trend: number | null = null
      if (prev && prev.p50Us > 0) {
        p50Trend = ((svc.p50Us - prev.p50Us) / prev.p50Us) * 100
      }
      return {
        ...svc,
        throughput: svc.spanCount / durationSec,
        apdex: apdexFromService(svc),
        p50Trend,
      }
    })
  }, [services, prevByService, rangeHours])

  const searchedServices = useMemo(() => {
    if (!search) return enrichedServices
    const q = search.toLowerCase()
    return enrichedServices.filter((s) => s.service.toLowerCase().includes(q))
  }, [enrichedServices, search])

  const { sorted: filteredServices, handleSort, sortIcon } =
    useSortableRows(searchedServices, 'spanCount', false, SORT_ASC_FIRST)

  const formatThroughput = (rps: number): string => {
    if (rps >= 1000) return `${(rps / 1000).toFixed(1)}K/s`
    if (rps >= 1) return `${rps.toFixed(1)}/s`
    if (rps >= 0.01) return `${(rps * 60).toFixed(1)}/min`
    return `${(rps * 3600).toFixed(1)}/hr`
  }

  const TrendIcon = ({ pct }: { pct: number | null }) => {
    if (pct === null) return <Minus size={12} style={{ color: 'var(--text-muted)' }} />
    if (Math.abs(pct) < 5) return <Minus size={12} style={{ color: 'var(--text-muted)' }} />
    if (pct > 0) return <TrendingUp size={12} style={{ color: '#ef4444' }} />
    return <TrendingDown size={12} style={{ color: '#22c55e' }} />
  }

  const columns: Column<EnrichedService, SortKey>[] = [
    { id: 'service', header: 'Service', sortKey: 'service', skeletonWidth: 140,
      render: (svc) => <span style={{ fontWeight: 600, color: 'var(--accent)' }}>{svc.service}</span> },
    { id: 'throughput', header: 'Throughput', sortKey: 'throughput', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (svc) => formatThroughput(svc.throughput) },
    { id: 'spanCount', header: <>Requests <SourceLabel source={sourceOf(services)} /></>, sortKey: 'spanCount', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (svc) => formatCount(svc.spanCount) },
    { id: 'errorRate', header: 'Error Rate', sortKey: 'errorRate', align: 'right', skeletonWidth: 60, className: 'mono',
      cellStyle: (svc) => ({ color: errorRateColor(svc.errorRate) }),
      render: (svc) => formatErrorRate(svc.errorRate) },
    { id: 'apdex', header: 'Apdex', sortKey: 'apdex', align: 'right', skeletonWidth: 60,
      render: (svc) => (
        <span
          className="mono"
          style={{ color: apdexColor(svc.apdex) }}
          title={apdexLabel(svc.apdex) + ` (T=${APDEX_T_US / 1000}ms)`}
        >
          {svc.apdex !== null ? svc.apdex.toFixed(2) : '-'}
        </span>
      ) },
    { id: 'p50Us', header: 'P50', sortKey: 'p50Us', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (svc) => formatDuration(svc.p50Us) },
    { id: 'trend', header: 'Trend', align: 'center', skeletonWidth: 60,
      cellTitle: (svc) => svc.p50Trend !== null ? `${svc.p50Trend > 0 ? '+' : ''}${svc.p50Trend.toFixed(0)}% vs prev period` : 'No previous data',
      render: (svc) => <TrendIcon pct={svc.p50Trend} /> },
    { id: 'p95Us', header: 'P95', sortKey: 'p95Us', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (svc) => formatDuration(svc.p95Us) },
    { id: 'p99Us', header: 'P99', sortKey: 'p99Us', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (svc) => formatDuration(svc.p99Us) },
  ]

  return (
    <div>
      {/* Header */}
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
          marginBottom: '1.5rem',
          flexWrap: 'wrap',
          gap: '0.75rem',
        }}
      >
        <h2 style={{ fontSize: '1.25rem', fontWeight: 700 }}>Services</h2>
        <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', flexWrap: 'wrap' }}>
          <SearchInput value={search} onChange={setSearch} placeholder="Filter services..." />
          <button
            onClick={() => setServerOnly((v) => !v)}
            title={serverOnly ? 'Showing server-kind entry points only. Click to show all span kinds.' : 'Showing all span kinds. Click to show entry points only.'}
            style={{
              padding: '5px 10px',
              borderRadius: 6,
              border: '1px solid var(--border)',
              fontSize: 12,
              cursor: 'pointer',
              background: serverOnly ? 'var(--accent)' : 'var(--surface)',
              color: serverOnly ? '#fff' : 'var(--text-muted)',
              fontWeight: 500,
              whiteSpace: 'nowrap',
            }}
          >
            {serverOnly ? 'Entry points' : 'All spans'}
          </button>
          <AutoRefresh value={refreshInterval} onChange={setRefreshInterval} onRefresh={refresh} />
          <TimeRangeSelector value={range} onChange={setRange} />
        </div>
      </div>

      <SortableTable
        columns={columns}
        rows={filteredServices}
        loading={loading}
        sort={{ handleSort, sortIcon }}
        emptyMessage={search ? 'No services match your filter' : 'No services found for this time range'}
        rowKey={(svc) => svc.service}
        onRowClick={(svc) =>
          navigate(`/services/${encodeURIComponent(svc.service)}?kind=${kindToParam(serverOnly ? 'server' : '')}`)
        }
      />
    </div>
  )
}
