import { useState, useMemo, type ReactElement } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api } from '../api/client'
import type { DependencySummary } from '../api/types'
import { TimeRangeSelector } from '../components/TimeRangeSelector'
import { ServiceSelect } from '../components/ServiceSelect'
import { getTimeRange } from '../utils/timeRange'
import { AutoRefresh } from '../components/AutoRefresh'
import { formatDuration, formatErrorRate, errorRateColor, formatCount } from '../utils/format'
import { DependencyDetailPanel } from './DependencyDetailPage'
import { useTimeRange } from '../contexts/useTimeRange'
import { SortableTable, type Column } from '../components/SortableTable'
import { CoverageNote } from '../components/CoverageNote'
import { SourceLabel } from '../components/SourceLabel'
import { sourceOf } from '../utils/dataSource'
import { useRangeQuery } from '../utils/useRangeQuery'
import { useSortableRows } from '../utils/useSortableRows'

type SortField = 'target' | 'targetType' | 'callCount' | 'errorCount' | 'errorRate' | 'p50Us' | 'p95Us' | 'p99Us'

// The two name columns start ascending, the numeric ones descending.
const SORT_ASC_FIRST: SortField[] = ['target', 'targetType']

export function DependenciesPage(): ReactElement {
  const { range, setRange } = useTimeRange()
  const [searchParams, setSearchParams] = useSearchParams()
  const [refreshInterval, setRefreshInterval] = useState(0)
  const [serviceFilter, setServiceFilter] = useState('')

  const { data, loading, refresh } = useRangeQuery(`${range}|${serviceFilter}`, async () => {
    const { from, to } = getTimeRange(range)
    const result = await api.getDependencies(from, to, serviceFilter || undefined)
    return { items: result.items, coveredFrom: result.coveredFrom, rangeEnd: new Date(to) }
  })
  const dependencies = useMemo(() => data?.items ?? [], [data])
  const coveredFrom = data?.coveredFrom
  const rangeEnd = data?.rangeEnd ?? null

  const { sorted, handleSort, sortIcon: sortIndicator } =
    useSortableRows(dependencies, 'callCount', false, SORT_ASC_FIRST)

  const selectedTarget = searchParams.get('target')
  const selectedType = searchParams.get('type')
  const selectedDep = useMemo(() => {
    if (!selectedTarget) return null
    return dependencies.find(d => d.target === selectedTarget && (!selectedType || d.targetType === selectedType)) ?? null
  }, [dependencies, selectedTarget, selectedType])

  const selectDep = (dep: DependencySummary) => {
    setSearchParams({ target: dep.target, type: dep.targetType })
  }

  const closeDep = () => {
    setSearchParams({})
  }

  const columns: Column<DependencySummary, SortField>[] = [
    { id: 'target', header: 'Target', sortKey: 'target', align: 'left', skeletonWidth: 120,
      render: (dep) => <span style={{ fontWeight: 600, color: 'var(--accent)' }}>{dep.target}</span> },
    { id: 'targetType', header: 'Type', sortKey: 'targetType', align: 'left', skeletonWidth: 120,
      render: (dep) => (
        <span
          style={{
            display: 'inline-block',
            padding: '0.125rem 0.5rem',
            borderRadius: '1rem',
            fontSize: '0.75rem',
            fontWeight: 600,
            background: 'rgba(59,130,246,0.15)',
            color: '#3b82f6',
          }}
        >
          {dep.targetType}
        </span>
      ) },
    { id: 'callCount', header: <>Calls <SourceLabel source={sourceOf(dependencies)} /></>, sortKey: 'callCount', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (dep) => formatCount(dep.callCount) },
    { id: 'errorCount', header: 'Errors', sortKey: 'errorCount', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (dep) => formatCount(dep.errorCount) },
    { id: 'errorRate', header: 'Error Rate', sortKey: 'errorRate', align: 'right', skeletonWidth: 60, className: 'mono',
      cellStyle: (dep) => ({ color: errorRateColor(dep.errorRate) }),
      render: (dep) => formatErrorRate(dep.errorRate) },
    { id: 'p50Us', header: 'P50', sortKey: 'p50Us', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (dep) => formatDuration(dep.p50Us) },
    { id: 'p95Us', header: 'P95', sortKey: 'p95Us', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (dep) => formatDuration(dep.p95Us) },
    { id: 'p99Us', header: 'P99', sortKey: 'p99Us', align: 'right', skeletonWidth: 60, className: 'mono',
      render: (dep) => formatDuration(dep.p99Us) },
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
        <h2 style={{ fontSize: '1.25rem', fontWeight: 700 }}>Dependencies</h2>
        <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem' }}>
          <ServiceSelect value={serviceFilter} onChange={setServiceFilter} range={range} />
          <AutoRefresh value={refreshInterval} onChange={setRefreshInterval} onRefresh={refresh} />
          <TimeRangeSelector value={range} onChange={setRange} />
        </div>
      </div>

      <CoverageNote coveredFrom={coveredFrom} rangeEnd={rangeEnd} subject="list" />

      <SortableTable
        columns={columns}
        rows={sorted}
        loading={loading}
        sort={{ handleSort, sortIcon: sortIndicator }}
        emptyMessage="No dependencies found"
        rowKey={(dep) => `${dep.target}-${dep.targetType}`}
        onRowClick={selectDep}
      />

      {/* Detail panel */}
      {selectedTarget && (
        <DependencyDetailPanel dependency={selectedDep} target={selectedTarget} targetType={selectedType ?? ''} range={range} onClose={closeDep} />
      )}
    </div>
  )
}
