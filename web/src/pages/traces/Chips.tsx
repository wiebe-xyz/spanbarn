import type { ReactElement } from 'react'
import type { SavedQuery } from '../../api/types'
import type { Exclusion } from './useProjectScope'

/** The saved queries of the project, applied on click and removed with the cross. */
export function SavedQueryChips({ queries, onApply, onDelete }: {
  queries: SavedQuery[]
  onApply: (q: SavedQuery) => void
  onDelete: (id: number) => void
}): ReactElement {
  return (
    <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginBottom: 12 }}>
      <span style={{ fontSize: 12, color: '#6b7280', alignSelf: 'center' }}>Saved:</span>
      {queries.map((q) => (
        <span
          key={q.id}
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: 6,
            background: '#1f2937',
            border: '1px solid #374151',
            borderRadius: 16,
            padding: '3px 10px',
            fontSize: 12,
            color: '#d1d5db',
            cursor: 'pointer',
          }}
        >
          <span onClick={() => onApply(q)}>{q.name}</span>
          <span
            onClick={() => onDelete(q.id)}
            style={{ color: '#6b7280', fontSize: 14, lineHeight: 1 }}
            title="Delete"
          >
            &times;
          </span>
        </span>
      ))}
    </div>
  )
}

/** The operations hidden from the results, each removable with the cross. */
export function ExclusionChips({ exclusions, onRemove }: {
  exclusions: Exclusion[]
  onRemove: (id: number) => void
}): ReactElement {
  return (
    <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginBottom: 12, alignItems: 'center' }}>
      <span style={{ fontSize: 12, color: '#6b7280' }}>Excluding:</span>
      {exclusions.map((e) => (
        <span
          key={e.id}
          style={{
            display: 'inline-flex', alignItems: 'center', gap: 5,
            background: 'rgba(239,68,68,0.1)', border: '1px solid rgba(239,68,68,0.3)',
            borderRadius: 12, padding: '2px 8px', fontSize: 12, color: '#fca5a5',
          }}
        >
          {e.operation}
          <span
            onClick={() => onRemove(e.id)}
            style={{ cursor: 'pointer', color: '#f87171', fontSize: 14, lineHeight: 1 }}
            title="Remove exclusion"
          >
            &times;
          </span>
        </span>
      ))}
    </div>
  )
}
