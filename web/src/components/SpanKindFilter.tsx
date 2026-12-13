import type { ReactElement } from 'react'
import { SPAN_KIND_OPTIONS } from '../utils/spanKind'

/** The span kind dropdown of the operations view. */
export function SpanKindFilter({ value, onChange }: { value: string; onChange: (kind: string) => void }): ReactElement {
  return (
    <select
      aria-label="Span kind"
      value={value}
      onChange={(e) => onChange(e.target.value)}
      style={{
        background: 'var(--surface)',
        border: '1px solid var(--border)',
        borderRadius: 6,
        padding: '6px 10px',
        color: 'var(--text)',
        fontSize: 13,
        outline: 'none',
      }}
    >
      {SPAN_KIND_OPTIONS.map((o) => (
        <option key={o.value} value={o.value}>{o.label}</option>
      ))}
    </select>
  )
}
