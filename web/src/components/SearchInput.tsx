import type { ReactElement } from 'react'
import { Search } from 'lucide-react'

// SearchInput is the filter box of the list pages: a text input with a
// magnifier inside its left edge.
export function SearchInput({ value, onChange, placeholder }: {
  value: string
  onChange: (value: string) => void
  placeholder: string
}): ReactElement {
  return (
    <div style={{ position: 'relative' }}>
      <Search size={14} style={{ position: 'absolute', left: 8, top: '50%', transform: 'translateY(-50%)', color: 'var(--text-muted)' }} />
      <input
        type="text"
        placeholder={placeholder}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        style={{
          background: 'var(--surface)',
          border: '1px solid var(--border)',
          borderRadius: 6,
          padding: '6px 10px 6px 28px',
          color: 'var(--text)',
          fontSize: 13,
          outline: 'none',
          width: 180,
        }}
      />
    </div>
  )
}
