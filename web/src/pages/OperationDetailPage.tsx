import { useState, useMemo, type ReactElement } from 'react'
import { useParams, Link } from 'react-router-dom'
import { ChevronRight } from 'lucide-react'
import { api } from '../api/client'
import type { TimeseriesBucket, TraceSummary } from '../api/types'
import { TimeRangeSelector } from '../components/TimeRangeSelector'
import { getTimeRange, RANGES } from '../utils/timeRange'
import { useRangeQuery } from '../utils/useRangeQuery'
import { formatDuration } from '../utils/format'
import { useTimeRange } from '../contexts/useTimeRange'
import { toChartData, averageLatencies } from '../operations/chartData'
import { OperationCharts } from '../operations/OperationCharts'
import { RecentTracesTable } from '../operations/RecentTracesTable'

const NO_DATA = { timeseries: [] as TimeseriesBucket[], traces: [] as TraceSummary[], compareTs: [] as TimeseriesBucket[] }

export function OperationDetailPage(): ReactElement {
  const { service, operation } = useParams<{ service: string; operation: string }>()
  const { range, setRange } = useTimeRange()
  const [compare, setCompare] = useState(false)

  const { data, loading } = useRangeQuery(`${service}|${operation}|${range}|${compare}`, async () => {
    if (!service || !operation) return NO_DATA
    const { from, to } = getTimeRange(range)
    // The compare line is the previous window of the same length, ending where this one starts.
    const hours = RANGES.find((r) => r.value === range)?.hours ?? 1
    const prevTo = new Date(from)
    const prevFrom = new Date(prevTo.getTime() - hours * 3600_000)
    const [current, recent, previous] = await Promise.all([
      api.getTimeseries(service, operation, from, to),
      api.searchTraces({ service, operation, from, to, limit: 20 }),
      compare ? api.getTimeseries(service, operation, prevFrom.toISOString(), prevTo.toISOString()) : null,
    ])
    return { timeseries: current ?? [], traces: recent ?? [], compareTs: previous ?? [] }
  })
  const timeseries = useMemo(() => data?.timeseries ?? [], [data])
  const compareTs = useMemo(() => data?.compareTs ?? [], [data])
  const traces = useMemo(() => data?.traces ?? [], [data])

  const chartData = toChartData(timeseries, compareTs, compare)
  const avg = averageLatencies(timeseries)

  if (loading) {
    return (
      <div>
        <div className="skeleton" style={{ height: 24, width: 300, marginBottom: 24 }} />
        <div className="skeleton" style={{ height: 200, marginBottom: 16 }} />
        <div className="skeleton" style={{ height: 200 }} />
      </div>
    )
  }

  return (
    <div>
      {/* Breadcrumb */}
      <div className="breadcrumb">
        <Link to="/services">Services</Link>
        <ChevronRight size={14} />
        <Link to={`/services/${encodeURIComponent(service!)}`}>{service}</Link>
        <ChevronRight size={14} />
        <span style={{ color: 'var(--text)' }}>{operation}</span>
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
        <h2 style={{ fontSize: '1.25rem', fontWeight: 700 }}>{operation}</h2>
        <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem' }}>
          <button
            onClick={() => setCompare((c) => !c)}
            style={{
              padding: '0.375rem 0.75rem',
              borderRadius: 6,
              border: '1px solid var(--border)',
              background: compare ? 'var(--accent)' : 'transparent',
              color: compare ? '#fff' : 'var(--text-muted)',
              fontSize: '0.8125rem',
              fontWeight: 600,
              cursor: 'pointer',
            }}
          >
            Compare
          </button>
          <TimeRangeSelector value={range} onChange={setRange} />
        </div>
      </div>

      {/* Duration stats — only show when we have data */}
      {chartData.length > 0 && (
        <>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: '0.75rem', marginBottom: '1rem' }}>
            {[
              { label: 'p50', value: avg.p50, color: '#3b82f6' },
              { label: 'p95', value: avg.p95, color: '#eab308' },
              { label: 'p99', value: avg.p99, color: '#ef4444' },
            ].map((s) => (
              <div key={s.label} className="card" style={{ textAlign: 'center' }}>
                <div style={{ fontSize: '0.75rem', color: 'var(--text-muted)', textTransform: 'uppercase', letterSpacing: '0.05em', marginBottom: 4 }}>
                  {s.label}
                </div>
                <div style={{ fontSize: '1.25rem', fontWeight: 700, color: s.color, fontFamily: "'SF Mono', 'Fira Code', monospace" }}>
                  {formatDuration(s.value)}
                </div>
              </div>
            ))}
          </div>

          <OperationCharts data={chartData} compare={compare} />
        </>
      )}

      <RecentTracesTable traces={traces} />
    </div>
  )
}
