import { useState, useMemo, type ReactElement } from 'react'
import { useParams, useNavigate, useSearchParams, Link } from 'react-router-dom'
import { ChevronRight } from 'lucide-react'
import {
  AreaChart,
  Area,
  XAxis,
  YAxis,
  Tooltip,
  ResponsiveContainer,
  CartesianGrid,
} from 'recharts'
import { api } from '../api/client'
import type { OperationSummary, TimeseriesBucket } from '../api/types'
import { TimeRangeSelector } from '../components/TimeRangeSelector'
import { getTimeRange } from '../utils/timeRange'
import { AutoRefresh } from '../components/AutoRefresh'
import { formatDuration, formatErrorRate, errorRateColor, formatCount } from '../utils/format'
import { useTimeRange } from '../contexts/useTimeRange'
import { ServiceVersions } from '../components/ServiceVersions'
import { useRangeQuery } from '../utils/useRangeQuery'
import { useSortableRows } from '../utils/useSortableRows'
import { SearchInput } from '../components/SearchInput'
import { SortableTable, type Column } from '../components/SortableTable'
import { SpanKindFilter } from '../components/SpanKindFilter'
import { kindToParam, parseKindParam } from '../utils/spanKind'

type EnrichedOperation = OperationSummary & { score: number }

// The sort keys this page's headers offer; the operation name is the only
// column that starts ascending.
const SORT_ASC_FIRST: (keyof EnrichedOperation)[] = ['operation']

export function OperationsPage(): ReactElement {
  const { service } = useParams<{ service: string }>()
  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const { range, setRange } = useTimeRange()
  const [refreshInterval, setRefreshInterval] = useState(0)
  const [search, setSearch] = useState('')
  // Initialize from the `kind` URL param so navigation from the Services page
  // carries its "Entry points / All spans" toggle.
  const [kindFilter, setKindFilter] = useState(() => parseKindParam(searchParams.get('kind')))

  const { data, loading, refresh } = useRangeQuery(`${service}|${range}|${kindFilter}`, async () => {
    if (!service) return { operations: [] as OperationSummary[], timeseries: [] as TimeseriesBucket[] }
    const { from, to } = getTimeRange(range)
    const [ops, ts] = await Promise.all([
      // kind filter is handled server-side so the backend only returns what we need
      api.getOperations(service, from, to, kindFilter),
      api.getTimeseries(service, '*', from, to),
    ])
    return { operations: ops ?? [], timeseries: ts ?? [] }
  })
  const operations = useMemo(() => data?.operations ?? [], [data])
  const timeseries = useMemo(() => data?.timeseries ?? [], [data])

  // Interestingness score: operations with errors or high tail-to-median ratio
  // surface first. errorRate * 100 weights errors heavily; p99/p50 ratio catches
  // operations that are usually fast but occasionally spike.
  const enrichedOps = useMemo<EnrichedOperation[]>(() =>
    operations.map((op) => ({
      ...op,
      score: op.errorRate * 100 + op.p99Us / Math.max(op.p50Us, 1),
    })), [operations])

  const searchedOps = useMemo(() => {
    if (!search) return enrichedOps
    const q = search.toLowerCase()
    return enrichedOps.filter((o) => o.operation.toLowerCase().includes(q) || (o.resource && o.resource.toLowerCase().includes(q)))
  }, [enrichedOps, search])

  const { sorted: filteredOps, handleSort, sortIcon } = useSortableRows(searchedOps, 'score', false, SORT_ASC_FIRST)

  const chartData = timeseries.map((b) => ({
    time: new Date(b.bucket).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }),
    p50: b.p50Us / 1000,
    p95: b.p95Us / 1000,
    p99: b.p99Us / 1000,
  }))

  const columns: Column<EnrichedOperation, keyof EnrichedOperation & string>[] = [
    { id: 'operation', header: 'Operation', sortKey: 'operation', skeletonWidth: 100, cellStyle: () => ({ maxWidth: 300 }),
      render: (op) => (
        <span
          style={{
            display: 'block',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
          }}
          title={op.operation}
        >
          {op.operation}
        </span>
      ) },
    { id: 'resource', header: 'Resource', sortKey: 'resource', skeletonWidth: 100, className: 'text-muted',
      render: (op) => op.resource || '-' },
    { id: 'kind', header: 'Kind', sortKey: 'kind', skeletonWidth: 100, className: 'text-muted',
      render: (op) => op.kind || '-' },
    { id: 'spanCount', header: 'Requests', sortKey: 'spanCount', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (op) => formatCount(op.spanCount) },
    { id: 'errorCount', header: 'Errors', sortKey: 'errorCount', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (op) => formatCount(op.errorCount) },
    { id: 'errorRate', header: 'Error Rate', sortKey: 'errorRate', align: 'right', skeletonWidth: 60, className: 'mono',
      cellStyle: (op) => ({ color: errorRateColor(op.errorRate) }),
      render: (op) => formatErrorRate(op.errorRate) },
    { id: 'p50Us', header: 'P50', sortKey: 'p50Us', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (op) => formatDuration(op.p50Us) },
    { id: 'p95Us', header: 'P95', sortKey: 'p95Us', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (op) => formatDuration(op.p95Us) },
    { id: 'p99Us', header: 'P99', sortKey: 'p99Us', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (op) => formatDuration(op.p99Us) },
  ]

  return (
    <div>
      {/* Breadcrumb */}
      <div className="breadcrumb">
        <Link to="/services">Services</Link>
        <ChevronRight size={14} />
        <span style={{ color: 'var(--text)' }}>{service}</span>
      </div>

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
        <h2 style={{ fontSize: '1.25rem', fontWeight: 700 }}>{service} Operations</h2>
        <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', flexWrap: 'wrap' }}>
          <SearchInput value={search} onChange={setSearch} placeholder="Filter operations..." />
          <SpanKindFilter
            value={kindFilter}
            onChange={(kind) => {
              setKindFilter(kind)
              setSearchParams({ kind: kindToParam(kind) }, { replace: true })
            }}
          />
          <AutoRefresh value={refreshInterval} onChange={setRefreshInterval} onRefresh={refresh} />
          <TimeRangeSelector value={range} onChange={setRange} />
        </div>
      </div>

      {/* Latency overview chart */}
      {chartData.length > 0 && (
        <div className="card" style={{ marginBottom: '1.5rem' }}>
          <div style={{ fontSize: '0.875rem', fontWeight: 600, marginBottom: '0.75rem' }}>
            Latency Overview (ms)
          </div>
          <ResponsiveContainer width="100%" height={200}>
            <AreaChart data={chartData}>
              <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" />
              <XAxis dataKey="time" tick={{ fontSize: 11, fill: 'var(--text-muted)' }} />
              <YAxis tick={{ fontSize: 11, fill: 'var(--text-muted)' }} />
              <Tooltip
                contentStyle={{
                  background: 'var(--surface)',
                  border: '1px solid var(--border)',
                  borderRadius: 8,
                  color: 'var(--text)',
                }}
              />
              <Area type="monotone" dataKey="p99" stroke="#ef4444" fill="#ef444420" stackId="1" />
              <Area type="monotone" dataKey="p95" stroke="#eab308" fill="#eab30820" stackId="2" />
              <Area type="monotone" dataKey="p50" stroke="#3b82f6" fill="#3b82f620" stackId="3" />
            </AreaChart>
          </ResponsiveContainer>
        </div>
      )}

      <SortableTable
        columns={columns}
        rows={filteredOps}
        loading={loading}
        sort={{ handleSort, sortIcon }}
        emptyMessage={search || kindFilter ? 'No operations match your filters' : 'No operations found'}
        rowKey={(op) => `${op.operation}-${op.resource}-${op.kind}`}
        onRowClick={(op) =>
          navigate(`/services/${encodeURIComponent(service!)}/operations/${encodeURIComponent(op.operation)}`)
        }
        minWidth={700}
      />

      {service && <ServiceVersions service={service} range={range} />}
    </div>
  )
}
