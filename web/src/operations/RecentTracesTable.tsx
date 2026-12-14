import type { ReactElement } from 'react'
import { useNavigate } from 'react-router-dom'
import type { TraceSummary } from '../api/types'
import { formatDuration } from '../utils/format'

function StatusBadge({ status }: { status: string }): ReactElement {
  const isError = status === 'ERROR'
  return (
    <span
      style={{
        display: 'inline-block',
        padding: '0.125rem 0.5rem',
        borderRadius: '1rem',
        fontSize: '0.75rem',
        fontWeight: 600,
        background: isError ? 'rgba(239,68,68,0.15)' : 'rgba(34,197,94,0.15)',
        color: isError ? '#ef4444' : '#22c55e',
      }}
    >
      {status || 'OK'}
    </span>
  )
}

export function RecentTracesTable({ traces }: { traces: TraceSummary[] }): ReactElement {
  const navigate = useNavigate()
  return (
    <div className="card" style={{ padding: 0, overflow: 'hidden' }}>
      <div style={{ padding: '1rem 1.25rem', borderBottom: '1px solid var(--border)' }}>
        <span style={{ fontSize: '0.875rem', fontWeight: 600 }}>Recent Traces</span>
      </div>
      <div style={{ overflowX: 'auto' }}>
        <table>
          <thead>
            <tr>
              <th>Trace ID</th>
              <th>Root Span</th>
              <th>Service</th>
              <th style={{ textAlign: 'right' }}>Duration</th>
              <th style={{ textAlign: 'right' }}>Spans</th>
              <th>Status</th>
              <th>Time</th>
            </tr>
          </thead>
          <tbody>
            {traces.length === 0 ? (
              <tr>
                <td colSpan={7} style={{ textAlign: 'center', color: 'var(--text-muted)', padding: '2rem' }}>
                  No traces found
                </td>
              </tr>
            ) : (
              traces.map((t) => (
                <tr key={t.traceId} style={{ cursor: 'pointer' }} onClick={() => navigate(`/traces/${t.traceId}`)}>
                  <td className="mono" style={{ fontSize: '0.8125rem', color: 'var(--accent)' }}>
                    {t.traceId.slice(0, 16)}...
                  </td>
                  <td>{t.rootSpanName}</td>
                  <td className="text-muted">{t.rootService}</td>
                  <td style={{ textAlign: 'right' }} className="mono">
                    {formatDuration(t.durationUs)}
                  </td>
                  <td style={{ textAlign: 'right' }} className="mono">
                    {t.spanCount}
                  </td>
                  <td>
                    <StatusBadge status={t.status} />
                  </td>
                  <td className="text-muted" style={{ fontSize: '0.8125rem' }}>
                    {new Date(t.startTime).toLocaleString()}
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
    </div>
  )
}
