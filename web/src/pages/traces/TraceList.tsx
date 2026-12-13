import type { ReactElement } from 'react'
import { useNavigate } from 'react-router-dom'
import type { TraceSummary } from '../../api/types'
import { TraceStructureBadges } from '../../components/TraceStructureBadges'
import { durationColor, formatDuration, statusColor, truncateId } from '../../traces/spanTree'
import { ExcludeButton } from './ExcludeButton'
import { buttonStyle, tdStyle, thStyle } from './tracesStyles'
import { PAGE_SIZE } from './useTracesData'

type Props = {
  traces: TraceSummary[]
  loading: boolean
  offset: number
  onPage: (offset: number) => void
  onExclude: (operation: string) => void
}

function rowBorder(trace: TraceSummary): string {
  if (trace.status === 'error') return '3px solid #ef4444'
  return trace.durationUs > 2_000_000 ? '3px solid #f97316' : '3px solid transparent'
}

function TraceRow({ trace, onExclude }: { trace: TraceSummary; onExclude: (operation: string) => void }): ReactElement {
  const navigate = useNavigate()
  return (
    <tr
      onClick={() => { if (trace.spansAvailable !== false) navigate(`/traces/${trace.traceId}`) }}
      style={{
        cursor: trace.spansAvailable === false ? 'default' : 'pointer',
        borderBottom: '1px solid #1f2937',
        borderLeft: rowBorder(trace),
      }}
    >
      <td style={tdStyle}>
        <code style={{ fontSize: 12 }}>{truncateId(trace.traceId)}</code>
      </td>
      <td style={{ ...tdStyle, display: 'flex', alignItems: 'center', gap: 6 }}>
        {trace.rootSpanName ? (
          <>
            <span>{trace.rootSpanName}</span>
            <ExcludeButton operation={trace.rootSpanName} onExclude={onExclude} />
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
  )
}

function Pagination({ count, offset, onPage }: { count: number; offset: number; onPage: (offset: number) => void }): ReactElement {
  const atStart = offset === 0
  const atEnd = count < PAGE_SIZE
  return (
    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 12, fontSize: 13 }}>
      <button
        onClick={() => onPage(Math.max(0, offset - PAGE_SIZE))}
        disabled={atStart}
        style={{ ...buttonStyle, opacity: atStart ? 0.5 : 1, cursor: atStart ? 'not-allowed' : 'pointer' }}
      >
        Previous
      </button>
      <span style={{ color: '#9ca3af' }}>
        Showing {offset + 1}{count > 0 ? ` - ${offset + count}` : ''}
      </span>
      <button
        onClick={() => onPage(offset + PAGE_SIZE)}
        disabled={atEnd}
        style={{ ...buttonStyle, opacity: atEnd ? 0.5 : 1, cursor: atEnd ? 'not-allowed' : 'pointer' }}
      >
        Next
      </button>
    </div>
  )
}

/** The individual traces of one operation, with paging. */
export function TraceList({ traces, loading, offset, onPage, onExclude }: Props): ReactElement {
  return (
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
              <TraceRow key={trace.traceId} trace={trace} onExclude={onExclude} />
            ))}
          </tbody>
        </table>
      </div>
      {traces.length > 0 && <Pagination count={traces.length} offset={offset} onPage={onPage} />}
    </>
  )
}
