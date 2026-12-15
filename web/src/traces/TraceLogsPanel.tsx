import type { ReactElement } from 'react'
import { Fragment, useEffect, useState } from 'react'
import type { LogEntry } from '../api/types'
import { api } from '../api/client'
import { TRACE_PANEL_COLORS, severityColor, severityLabel } from '../utils/severity'

const LOG_WINDOW_MS = 30 * 24 * 60 * 60 * 1000

// TraceLogsPanel lists the logs that carry a trace id, newest window of 30
// days, and expands a row to show its attributes.
export function TraceLogsPanel({ traceId }: { traceId: string | undefined }): ReactElement {
  const [logs, setLogs] = useState<LogEntry[]>([])
  const [logsTotal, setLogsTotal] = useState(0)
  const [logsLoading, setLogsLoading] = useState(true)
  const [expandedLogIds, setExpandedLogIds] = useState<Set<number>>(new Set())

  useEffect(() => {
    if (!traceId) return
    const now = new Date()
    const from = new Date(now.getTime() - LOG_WINDOW_MS).toISOString()
    const to = now.toISOString()
    void api.getLogs({ traceId, from, to, limit: 200 })
      .then((resp) => {
        setLogs(resp?.logs ?? [])
        setLogsTotal(resp?.total ?? 0)
      })
      .catch(() => {})
      .finally(() => setLogsLoading(false))
  }, [traceId])

  const toggleLogExpand = (id: number) => {
    setExpandedLogIds((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  return (
    <div style={{ marginTop: 24 }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
        <h2 style={{ fontSize: 14, fontWeight: 600, margin: 0 }}>
          Logs
        </h2>
        {!logsLoading && (
          <span style={{ fontSize: 11, color: '#9ca3af' }}>
            {logsTotal > 0 ? `${logsTotal} matching` : 'none found'}
          </span>
        )}
      </div>

      {logsLoading ? (
        <div style={{ padding: '1rem', color: '#9ca3af', fontSize: 13 }}>Loading logs…</div>
      ) : logs.length === 0 ? (
        <div style={{ padding: '0.75rem', color: '#9ca3af', fontSize: 13, border: '1px solid #1f2937', borderRadius: 6 }}>
          No logs found for this trace.
        </div>
      ) : (
        <div style={{ border: '1px solid #1f2937', borderRadius: 6, overflow: 'hidden' }}>
          <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: '0.8125rem', tableLayout: 'fixed' }}>
            <colgroup>
              <col style={{ width: '130px' }} />
              <col style={{ width: '56px' }} />
              <col style={{ width: 'auto' }} />
            </colgroup>
            <tbody>
              {logs.map((log) => {
                const expanded = expandedLogIds.has(log.id)
                return (
                  <Fragment key={log.id}>
                    <tr
                      onClick={() => toggleLogExpand(log.id)}
                      style={{ cursor: 'pointer', borderBottom: expanded ? 'none' : '1px solid #1f2937' }}
                      onMouseEnter={(e) => (e.currentTarget.style.background = 'rgba(255,255,255,0.03)')}
                      onMouseLeave={(e) => (e.currentTarget.style.background = '')}
                    >
                      <td style={{ padding: '0.3rem 0.6rem', color: '#6b7280', whiteSpace: 'nowrap', fontFamily: 'monospace', fontSize: '0.7rem' }}>
                        {new Date(log.ingestedAt).toLocaleTimeString()}
                      </td>
                      <td style={{ padding: '0.3rem 0.4rem', textAlign: 'center' }}>
                        <span style={{
                          display: 'inline-block',
                          padding: '0.1rem 0.3rem',
                          borderRadius: '0.2rem',
                          fontSize: '0.65rem',
                          fontWeight: 700,
                          color: severityColor(log.severityNumber, TRACE_PANEL_COLORS),
                          background: severityColor(log.severityNumber, TRACE_PANEL_COLORS) + '22',
                          fontFamily: 'monospace',
                        }}>
                          {severityLabel(log.severityNumber, log.severityText)}
                        </span>
                      </td>
                      <td style={{ padding: '0.3rem 0.4rem', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', color: '#e5e7eb' }}>
                        {log.body || <span style={{ color: '#6b7280' }}>(empty)</span>}
                      </td>
                    </tr>
                    {expanded && (
                      <tr style={{ borderBottom: '1px solid #1f2937' }}>
                        <td colSpan={3} style={{ padding: '0.4rem 0.6rem 0.6rem', background: 'rgba(255,255,255,0.01)' }}>
                          <pre style={{
                            margin: 0,
                            padding: '0.4rem',
                            borderRadius: '0.3rem',
                            background: '#111827',
                            fontSize: '0.7rem',
                            overflow: 'auto',
                            maxHeight: '200px',
                            whiteSpace: 'pre-wrap',
                            wordBreak: 'break-word',
                            color: '#9ca3af',
                          }}>
                            {JSON.stringify(log.attributes, null, 2)}
                          </pre>
                        </td>
                      </tr>
                    )}
                  </Fragment>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
