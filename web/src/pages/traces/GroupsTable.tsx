import type { ReactElement } from 'react'
import type { TraceGroupSummary } from '../../api/types'
import { SourceLabel } from '../../components/SourceLabel'
import { sourceOf } from '../../utils/dataSource'
import { durationColor, formatDuration } from '../../traces/spanTree'
import { ExcludeButton } from './ExcludeButton'
import { tdStyle, thStyle } from './tracesStyles'

type Props = {
  groups: TraceGroupSummary[]
  loading: boolean
  onOpen: (operation: string, service: string) => void
  onExclude: (operation: string) => void
}

/** The per-operation aggregate table of the grouped view. */
export function GroupsTable({ groups, loading, onOpen, onExclude }: Props): ReactElement {
  return (
    <div style={{ overflowX: 'auto' }}>
      <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 13 }}>
        <thead>
          <tr style={{ borderBottom: '1px solid #374151' }}>
            <th style={thStyle}>Operation</th>
            <th style={thStyle}>Service</th>
            <th style={thStyle}>
              Count <SourceLabel source={sourceOf(groups)} />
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
                onClick={() => onOpen(g.operation, g.service)}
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
                    <ExcludeButton operation={g.operation} onExclude={onExclude} />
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
  )
}
