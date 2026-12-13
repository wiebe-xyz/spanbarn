import type { ReactElement, ReactNode } from 'react'
import { sortAlpha } from '../../utils/sortAlpha'
import type { Filters } from './tracesFilters'
import { inputStyle } from './tracesStyles'
import type { ViewMode } from './useTracesData'

type Props = {
  filters: Filters
  viewMode: ViewMode
  services: string[]
  onChange: (key: keyof Filters, value: string | boolean) => void
}

function Field({ label, children }: { label: string; children: ReactNode }): ReactElement {
  return (
    <label style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
      <span style={{ fontSize: 12, color: '#9ca3af' }}>{label}</span>
      {children}
    </label>
  )
}

/** The fixed filter inputs. The grouped view shows fewer of them than the detail view. */
export function FilterFields({ filters, viewMode, services, onChange }: Props): ReactElement {
  const detail = viewMode === 'detail'
  return (
    <div
      style={{
        display: 'grid',
        gridTemplateColumns: 'repeat(auto-fill, minmax(160px, 1fr))',
        gap: 12,
        marginBottom: 12,
      }}
    >
      <Field label="Service">
        <select value={filters.service} onChange={(e) => onChange('service', e.target.value)} style={inputStyle}>
          <option value="">All services</option>
          {sortAlpha(services).map((s) => (
            <option key={s} value={s}>{s}</option>
          ))}
        </select>
      </Field>

      {detail && (
        <Field label="Operation">
          <input
            type="text"
            placeholder="e.g. GET /api/users"
            value={filters.operation}
            onChange={(e) => onChange('operation', e.target.value)}
            style={inputStyle}
          />
        </Field>
      )}

      <Field label="Status">
        <select value={filters.status} onChange={(e) => onChange('status', e.target.value)} style={inputStyle}>
          <option value="">All</option>
          <option value="error">Error</option>
          <option value="ok">OK</option>
        </select>
      </Field>

      <Field label="Min Duration (ms)">
        <input
          type="number"
          min="0"
          step="1"
          placeholder="0"
          value={filters.minDurationMs}
          onChange={(e) => onChange('minDurationMs', e.target.value)}
          style={inputStyle}
        />
      </Field>

      {detail && (
        <Field label="Min Spans">
          <input
            type="number"
            min="0"
            step="1"
            placeholder="0"
            value={filters.minSpans}
            onChange={(e) => onChange('minSpans', e.target.value)}
            style={inputStyle}
          />
        </Field>
      )}

      <Field label="From">
        <input
          type="datetime-local"
          value={filters.from}
          onChange={(e) => onChange('from', e.target.value)}
          style={inputStyle}
        />
      </Field>

      <Field label="To">
        <input
          type="datetime-local"
          value={filters.to}
          onChange={(e) => onChange('to', e.target.value)}
          style={inputStyle}
        />
      </Field>

      {detail && (
        <Field label="Structure">
          <select
            aria-label="Structure"
            value={filters.structure}
            onChange={(e) => onChange('structure', e.target.value)}
            style={inputStyle}
          >
            <option value="">All traces</option>
            <option value="orphans">Has orphan spans</option>
            <option value="rootless">No root span</option>
          </select>
        </Field>
      )}

      {detail && (
        <Field label="Root traces only">
          <select
            value={filters.rootOnly ? 'true' : 'false'}
            onChange={(e) => onChange('rootOnly', e.target.value === 'true')}
            style={inputStyle}
          >
            {/* Natural order: the default first. */}
            <option value="true">Yes (default)</option>
            <option value="false">All traces</option>
          </select>
        </Field>
      )}
    </div>
  )
}
