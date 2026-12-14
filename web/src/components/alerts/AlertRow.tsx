import type { ReactElement } from 'react'
import { Pencil, Trash2, Check } from 'lucide-react'
import type { Alert } from '../../api/types'
import { ALERT_KINDS } from '../../utils/alertKinds'

function relativeTime(iso: string) {
  const diff = Date.now() - new Date(iso).getTime()
  const m = Math.floor(diff / 60000)
  if (m < 60) return `${m}m ago`
  const h = Math.floor(m / 60)
  if (h < 24) return `${h}h ago`
  return `${Math.floor(h / 24)}d ago`
}

type AlertRowProps = {
  alert: Alert
  onToggleEnabled: (a: Alert) => void
  onEdit: (a: Alert) => void
  onDelete: (id: number) => void
}

// AlertRow is one alert in the list: what it watches, its condition, who is
// notified, when it last fired and the enable, edit and delete controls.
export function AlertRow({ alert: a, onToggleEnabled, onEdit, onDelete }: AlertRowProps): ReactElement {
  const kind = ALERT_KINDS[a.type]
  const badge = kind.badge
  return (
    <tr>
      <td>
        {kind.scope === 'metric' ? (
          <span style={{ fontWeight: 600, fontFamily: 'monospace', fontSize: '0.8125rem' }}>{a.metricName}</span>
        ) : (
          <>
            <span style={{ fontWeight: 600 }}>{a.service}</span>
            {a.operation && (
              <span style={{ color: 'var(--text-muted)', fontSize: '0.8125rem' }}>
                {' '}/ {a.operation}
              </span>
            )}
          </>
        )}
      </td>
      <td>
        <span
          style={{
            display: 'inline-block',
            padding: '0.125rem 0.5rem',
            borderRadius: '1rem',
            fontSize: '0.6875rem',
            fontWeight: 700,
            background: badge.bg,
            color: badge.color,
          }}
        >
          {badge.label}
        </span>
      </td>
      <td className="mono" style={{ fontSize: '0.8125rem' }}>
        {kind.condition(a)}
        <span style={{ color: 'var(--text-muted)', fontSize: '0.75rem', marginLeft: '0.375rem' }}>
          {kind.duration(a)}
        </span>
      </td>
      <td style={{ fontSize: '0.8125rem', color: 'var(--text-muted)' }}>
        {a.webhookUrl && <span title={a.webhookUrl}>webhook</span>}
        {a.webhookUrl && a.email && <span style={{ margin: '0 0.25rem' }}>·</span>}
        {a.email && <span>{a.email}</span>}
        {!a.webhookUrl && !a.email && <span style={{ opacity: 0.5 }}>—</span>}
      </td>
      <td style={{ fontSize: '0.8125rem', color: 'var(--text-muted)' }}>
        {a.lastTriggeredAt ? relativeTime(a.lastTriggeredAt) : '—'}
      </td>
      <td>
        <button
          onClick={() => onToggleEnabled(a)}
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: '0.25rem',
            padding: '0.125rem 0.625rem',
            borderRadius: '1rem',
            fontSize: '0.6875rem',
            fontWeight: 600,
            border: 'none',
            cursor: 'pointer',
            background: a.enabled ? 'rgba(34,197,94,0.15)' : 'rgba(148,163,184,0.15)',
            color: a.enabled ? '#22c55e' : '#94a3b8',
          }}
          title={a.enabled ? 'Click to disable' : 'Click to enable'}
        >
          {a.enabled ? <><Check size={10} /> Active</> : 'Paused'}
        </button>
      </td>
      <td style={{ textAlign: 'right', whiteSpace: 'nowrap' }}>
        <button
          className="btn"
          style={{ padding: '0.25rem 0.5rem', marginRight: '0.25rem' }}
          onClick={() => onEdit(a)}
          title="Edit"
        >
          <Pencil size={13} />
        </button>
        <button
          className="btn"
          style={{ padding: '0.25rem 0.5rem', color: '#ef4444' }}
          onClick={() => onDelete(a.id)}
          title="Delete"
        >
          <Trash2 size={13} />
        </button>
      </td>
    </tr>
  )
}
