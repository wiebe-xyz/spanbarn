import { useState, useEffect } from 'react'
import { HardDrive, MemoryStick } from 'lucide-react'
import { fetchJSON } from '../../api/client'
import { formatBytes, formatNumber } from './format'
import { StatTile } from './StatTile'

type DBSize = {
  dbSizeBytes: number
  spoolSizeBytes: number
}
type DBCounts = {
  spanCount: number
  aggregateCount: number
  errorSampleCount: number
}
type RuntimeStats = {
  allocBytes: number
  sysBytes: number
  numGC: number
}

export function SystemHealthPanel() {
  const [size, setSize] = useState<DBSize | null>(null)
  const [counts, setCounts] = useState<DBCounts | null>(null)
  const [runtime, setRuntime] = useState<RuntimeStats | null>(null)

  useEffect(() => {
    fetchJSON<DBSize>('/api/v1/stats/db-size').then(setSize).catch(() => {})
    fetchJSON<RuntimeStats>('/api/v1/stats/runtime').then(setRuntime).catch(() => {})
    fetchJSON<DBCounts>('/api/v1/stats/counts').then(setCounts).catch(() => {})
  }, [])

  return (
    <div className="card" style={{ marginBottom: '1.5rem' }}>
      <div style={{ fontWeight: 700, fontSize: '0.875rem', marginBottom: '0.75rem' }}>
        System Health
      </div>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))', gap: '1rem' }}>
        <StatTile label="Database" icon={<HardDrive size={14} color="var(--accent)" />}
          value={size ? formatBytes(size.dbSizeBytes) : null} loading={!size} />
        <StatTile label="Spool"
          value={size ? formatBytes(size.spoolSizeBytes) : null} loading={!size} />
        <StatTile label="Memory" icon={<MemoryStick size={14} color="var(--accent)" />}
          value={runtime ? formatBytes(runtime.allocBytes) : null}
          sub={runtime ? `of ${formatBytes(runtime.sysBytes)} sys` : undefined}
          loading={!runtime} />
        <StatTile label="Spans"
          value={counts ? formatNumber(counts.spanCount) : null} loading={!counts} />
        <StatTile label="Aggregates"
          value={counts ? formatNumber(counts.aggregateCount) : null} loading={!counts} />
        <StatTile label="Error Samples"
          value={counts ? formatNumber(counts.errorSampleCount) : null} loading={!counts} />
      </div>
    </div>
  )
}
