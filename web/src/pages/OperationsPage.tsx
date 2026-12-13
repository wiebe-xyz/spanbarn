import { useState, useMemo, type ReactElement } from 'react'
import { useParams, useNavigate, useSearchParams, Link } from 'react-router-dom'
import { ChevronRight, Search } from 'lucide-react'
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
  // carries its "Entry points / All spans" toggle. 'all' maps to '' (all kinds);
  // absent means a direct/breadcrumb visit and keeps the 'server' default that
  // surfaces entry-point operations.
  const initialKind = searchParams.get('kind')
  const [kindFilter, setKindFilter] = useState(
    initialKind === null ? 'server' : initialKind === 'all' ? '' : initialKind,
  )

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
          <div style={{ position: 'relative' }}>
            <Search size={14} style={{ position: 'absolute', left: 8, top: '50%', transform: 'translateY(-50%)', color: 'var(--text-muted)' }} />
            <input
              type="text"
              placeholder="Filter operations..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              style={{
                background: 'var(--surface)',
                border: '1px solid var(--border)',
                borderRadius: 6,
                padding: '6px 10px 6px 28px',
                color: 'var(--text)',
                fontSize: 13,
                outline: 'none',
                width: 180,
              }}
            />
          </div>
          <select
            value={kindFilter}
            onChange={(e) => {
              setKindFilter(e.target.value)
              setSearchParams({ kind: e.target.value || 'all' }, { replace: true })
            }}
            style={{
              background: 'var(--surface)',
              border: '1px solid var(--border)',
              borderRadius: 6,
              padding: '6px 10px',
              color: 'var(--text)',
              fontSize: 13,
              outline: 'none',
            }}
          >
            <option value="">All</option>
            <option value="consumer">Consumer</option>
            <option value="server">Entry points (server)</option>
            <option value="internal">Internal</option>
            <option value="client">Outbound (client)</option>
            <option value="producer">Producer</option>
          </select>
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

      {/* Operations table */}
      <div className="card" style={{ padding: 0, overflow: 'hidden' }}>
        <div style={{ overflowX: 'auto' }}>
        <table style={{ minWidth: 700 }}>
          <thead>
            <tr>
              <th style={{ cursor: 'pointer' }} onClick={() => handleSort('operation')}>Operation{sortIcon('operation')}</th>
              <th style={{ cursor: 'pointer' }} onClick={() => handleSort('resource')}>Resource{sortIcon('resource')}</th>
              <th style={{ cursor: 'pointer' }} onClick={() => handleSort('kind')}>Kind{sortIcon('kind')}</th>
              <th style={{ textAlign: 'right', cursor: 'pointer' }} onClick={() => handleSort('spanCount')}>Requests{sortIcon('spanCount')}</th>
              <th style={{ textAlign: 'right', cursor: 'pointer' }} onClick={() => handleSort('errorCount')}>Errors{sortIcon('errorCount')}</th>
              <th style={{ textAlign: 'right', cursor: 'pointer' }} onClick={() => handleSort('errorRate')}>Error Rate{sortIcon('errorRate')}</th>
              <th style={{ textAlign: 'right', cursor: 'pointer' }} onClick={() => handleSort('p50Us')}>P50{sortIcon('p50Us')}</th>
              <th style={{ textAlign: 'right', cursor: 'pointer' }} onClick={() => handleSort('p95Us')}>P95{sortIcon('p95Us')}</th>
              <th style={{ textAlign: 'right', cursor: 'pointer' }} onClick={() => handleSort('p99Us')}>P99{sortIcon('p99Us')}</th>
            </tr>
          </thead>
          <tbody>
            {loading
              ? Array.from({ length: 5 }).map((_, i) => (
                  <tr key={i}>
                    {Array.from({ length: 9 }).map((__, j) => (
                      <td key={j}>
                        <div className="skeleton" style={{ height: 18, width: j < 3 ? 100 : 60 }} />
                      </td>
                    ))}
                  </tr>
                ))
              : filteredOps.length === 0
                ? (
                    <tr>
                      <td colSpan={9} style={{ textAlign: 'center', color: 'var(--text-muted)', padding: '2rem' }}>
                        {search || kindFilter ? 'No operations match your filters' : 'No operations found'}
                      </td>
                    </tr>
                  )
                : filteredOps.map((op) => (
                    <tr
                      key={`${op.operation}-${op.resource}-${op.kind}`}
                      style={{ cursor: 'pointer' }}
                      onClick={() =>
                        navigate(
                          `/services/${encodeURIComponent(service!)}/operations/${encodeURIComponent(op.operation)}`,
                        )
                      }
                    >
                      <td style={{ maxWidth: 300 }}>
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
                      </td>
                      <td className="text-muted">{op.resource || '-'}</td>
                      <td className="text-muted">{op.kind || '-'}</td>
                      <td style={{ textAlign: 'right' }} className="mono">
                        {formatCount(op.spanCount)}
                      </td>
                      <td style={{ textAlign: 'right' }} className="mono">
                        {formatCount(op.errorCount)}
                      </td>
                      <td style={{ textAlign: 'right', color: errorRateColor(op.errorRate) }} className="mono">
                        {formatErrorRate(op.errorRate)}
                      </td>
                      <td style={{ textAlign: 'right' }} className="mono">
                        {formatDuration(op.p50Us)}
                      </td>
                      <td style={{ textAlign: 'right' }} className="mono">
                        {formatDuration(op.p95Us)}
                      </td>
                      <td style={{ textAlign: 'right' }} className="mono">
                        {formatDuration(op.p99Us)}
                      </td>
                    </tr>
                  ))}
          </tbody>
        </table>
        </div>
      </div>

      {service && <ServiceVersions service={service} range={range} />}
    </div>
  )
}
