import type { ReactElement } from 'react'
import type { ProjectRow } from './useProjectSettings'

// A rejected save leaves the form as typed; this says why instead of resetting
// the button as if nothing happened.
export function SaveError({ message }: { message: string | null }): ReactElement | null {
  if (!message) return null
  return (
    <div role="alert" style={{ fontSize: '0.75rem', color: 'var(--error, #ef4444)', marginTop: 8 }}>
      Could not save: {message}
    </div>
  )
}

export type InputColumn<F extends Record<string, string>> = {
  field: keyof F & string
  header: string
  min: string
  placeholder: string
}

type Props<F extends Record<string, string>> = {
  rows: ProjectRow<F>[]
  columns: InputColumn<F>[]
  // Optional read-only column between the inputs and the save button.
  derived?: { header: string; render: (row: ProjectRow<F>) => string }
  rowKey: (row: ProjectRow<F>) => string
  saving: string | null
  savedKey: string | null
  onChange: (projectId: number, field: keyof F & string, value: string) => void
  onSave: (row: ProjectRow<F>) => void
}

const headerStyle = (align: 'left' | 'right'): React.CSSProperties => ({
  textAlign: align,
  padding: '0.375rem 0.5rem',
  fontWeight: 600,
  color: 'var(--text-muted)',
  fontSize: '0.75rem',
})

const inputStyle: React.CSSProperties = {
  padding: '0.3rem 0.5rem',
  fontSize: '0.8125rem',
  width: 90,
  textAlign: 'right',
}

export function ProjectSettingsTable<F extends Record<string, string>>(
  { rows, columns, derived, rowKey, saving, savedKey, onChange, onSave }: Props<F>,
): ReactElement {
  return (
    <div style={{ overflowX: 'auto' }}>
      <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: '0.8125rem' }}>
        <thead>
          <tr style={{ borderBottom: '1px solid var(--border)' }}>
            <th style={headerStyle('left')}>Project</th>
            {columns.map(c => <th key={c.field} style={headerStyle('right')}>{c.header}</th>)}
            {derived && <th style={headerStyle('left')}>{derived.header}</th>}
            <th style={{ width: 60 }} />
          </tr>
        </thead>
        <tbody>
          {rows.map(row => {
            const key = rowKey(row)
            return (
              <tr key={row.id} style={{ borderBottom: '1px solid var(--border)' }}>
                <td style={{ padding: '0.375rem 0.5rem' }}>
                  <span style={{ fontFamily: 'var(--font-mono)', fontSize: '0.75rem' }}>{row.slug}</span>
                </td>
                {columns.map(c => (
                  <td key={c.field} style={{ padding: '0.375rem 0.5rem', textAlign: 'right' }}>
                    <input
                      type="number"
                      min={c.min}
                      placeholder={c.placeholder}
                      value={row[c.field]}
                      onChange={e => onChange(row.id, c.field, e.target.value)}
                      style={inputStyle}
                    />
                  </td>
                ))}
                {derived && (
                  <td style={{ padding: '0.375rem 0.5rem', color: 'var(--text-muted)', fontSize: '0.75rem' }}>
                    {derived.render(row)}
                  </td>
                )}
                <td style={{ padding: '0.375rem 0.5rem' }}>
                  <button onClick={() => onSave(row)} disabled={saving === key} className="btn btn-sm">
                    {savedKey === key ? '✓' : saving === key ? '…' : 'Save'}
                  </button>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
