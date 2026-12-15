import type { ReactElement } from 'react'
import React, { useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { SpanWaterfall } from '../components/SpanWaterfall'
import { TraceLogsPanel } from '../traces/TraceLogsPanel'
import { formatDuration } from '../traces/spanTree'
import { usePinnedTrace } from '../traces/usePinnedTrace'
import { useTrace } from '../traces/useTrace'

export function TraceDetailPage(): ReactElement {
  const { traceId } = useParams<{ traceId: string }>()
  const navigate = useNavigate()
  const { trace, loading, error } = useTrace(traceId)
  const { pinned, pinLabel, pinning, toggle: handlePin } = usePinnedTrace(traceId, trace?.name)
  const [copied, setCopied] = useState(false)

  const copyTraceId = async () => {
    if (!traceId) return
    try {
      await navigator.clipboard.writeText(traceId)
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    } catch {
      /* clipboard not available */
    }
  }

  const onBack = () => void navigate('/traces')

  if (loading) {
    return (
      <div style={{ padding: 24, color: '#9ca3af' }}>Loading trace...</div>
    )
  }

  if (error) {
    return (
      <div style={{ padding: 24 }}>
        <button onClick={onBack} style={backButtonStyle}>
          Back to Traces
        </button>
        <div
          style={{
            marginTop: 16,
            padding: '8px 12px',
            background: 'rgba(239,68,68,0.1)',
            border: '1px solid #ef4444',
            borderRadius: 6,
            color: '#ef4444',
            fontSize: 13,
          }}
        >
          {error}
        </div>
      </div>
    )
  }

  if (!trace) return <div />

  const uniqueServices = new Set(trace.spans.map((s) => s.service))

  return (
    <div>
      {/* Back button */}
      <button onClick={onBack} style={backButtonStyle}>
        Back to Traces
      </button>

      {/* Header */}
      <div style={{ marginTop: 8, marginBottom: 12 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 2 }}>
          <h1 style={{ fontSize: 18, fontWeight: 600, margin: 0 }}>
            {trace.name || 'Trace Detail'}
          </h1>
          <button
            onClick={() => void handlePin()}
            disabled={pinning}
            style={{
              background: pinned ? 'var(--accent, #6366f1)' : 'transparent',
              border: '1px solid ' + (pinned ? 'var(--accent, #6366f1)' : '#374151'),
              borderRadius: 4,
              padding: '2px 8px',
              color: pinned ? '#fff' : '#9ca3af',
              fontSize: 11,
              cursor: 'pointer',
              flexShrink: 0,
            }}
            title={pinned ? `Pinned: ${pinLabel}` : 'Pin this trace to retain its logs'}
          >
            {pinning ? '…' : pinned ? '★ Pinned' : '☆ Pin'}
          </button>
        </div>
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 6,
            fontSize: 12,
            color: '#9ca3af',
            marginBottom: 6,
            flexWrap: 'wrap',
          }}
        >
          <code style={{ fontSize: 11, wordBreak: 'break-all' }}>{traceId}</code>
          <button
            onClick={() => void copyTraceId()}
            style={{
              background: 'transparent',
              border: '1px solid #374151',
              borderRadius: 4,
              padding: '1px 6px',
              color: '#9ca3af',
              fontSize: 11,
              cursor: 'pointer',
              flexShrink: 0,
            }}
          >
            {copied ? 'Copied!' : 'Copy'}
          </button>
        </div>

        {/* Summary stats */}
        <div style={{ display: 'flex', gap: 12, fontSize: 12 }}>
          <div>
            <span style={{ color: '#9ca3af', fontSize: 11, marginRight: 4 }}>Duration</span>
            <span style={{ fontWeight: 600, color: '#e5e7eb' }}>{formatDuration(trace.durationUs)}</span>
          </div>
          <div>
            <span style={{ color: '#9ca3af', fontSize: 11, marginRight: 4 }}>Services</span>
            <span style={{ fontWeight: 600, color: '#e5e7eb' }}>{uniqueServices.size}</span>
          </div>
          <div>
            <span style={{ color: '#9ca3af', fontSize: 11, marginRight: 4 }}>Spans</span>
            <span style={{ fontWeight: 600, color: '#e5e7eb' }}>
              {trace.spans.length}
              {trace.truncated ? ` of ${trace.totalSpans}` : ''}
            </span>
          </div>
        </div>
        {trace.truncated && (
          <div style={{ marginTop: 8, padding: '6px 10px', background: 'rgba(234,179,8,0.1)', border: '1px solid rgba(234,179,8,0.3)', borderRadius: 6, fontSize: 12, color: '#facc15' }}>
            Showing first {trace.spans.length} of {trace.totalSpans} spans — large traces are truncated for performance.
          </div>
        )}
      </div>

      {/* Waterfall */}
      <div style={{ overflowX: 'auto' }}>
        <SpanWaterfall spans={trace.spans} totalDurationUs={trace.durationUs} />
      </div>

      <TraceLogsPanel traceId={traceId} />
    </div>
  )
}

const backButtonStyle: React.CSSProperties = {
  background: 'transparent',
  border: '1px solid #374151',
  borderRadius: 6,
  padding: '4px 10px',
  color: '#9ca3af',
  fontSize: 12,
  cursor: 'pointer',
}
