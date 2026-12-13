import type { ReactElement } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../../api/client'
import { compareUrl } from '../../filters/compareLink'
import type { FilterExpr } from '../../filters/model'
import type { Filters } from './tracesFilters'
import { buttonStyle, outlineButtonStyle } from './tracesStyles'
import type { ViewMode } from './useTracesData'

type Props = {
  filters: Filters
  viewMode: ViewMode
  projectId: number
  /** The fixed fields and the attribute filters as one expression, what Save and Compare use. */
  savedExpr: FilterExpr
  canSave: boolean
  savingQuery: boolean
  onSearch: () => void
  onSave: () => void
}

/** Search, trace health, compare, and in the detail view export and save. */
export function FilterActions({ filters, viewMode, projectId, savedExpr, canSave, savingQuery, onSearch, onSave }: Props): ReactElement {
  const navigate = useNavigate()
  return (
    <div style={{ display: 'flex', gap: 8 }}>
      <button onClick={onSearch} style={buttonStyle}>
        Search
      </button>
      <button
        onClick={() => navigate('/trace-health')}
        style={outlineButtonStyle}
        title="Orphan spans, rootless traces, single-span traces and span names"
      >
        Trace health
      </button>
      <button
        onClick={() =>
          navigate(compareUrl({ projectId, selection: savedExpr, fromMs: new Date(filters.from).getTime() }))
        }
        disabled={!canSave}
        style={{ ...outlineButtonStyle, opacity: canSave ? 1 : 0.5 }}
        title="Rank the attributes whose values differ between these spans and all other spans"
      >
        Compare attributes
      </button>
      {viewMode === 'detail' && (
        <>
          <a
            href={api.getExportUrl(
              new Date(filters.from).toISOString(),
              new Date(filters.to).toISOString(),
              filters.service || undefined,
              filters.status && filters.status !== 'all' ? filters.status : undefined,
            )}
            download="spans.ndjson"
            style={{
              ...outlineButtonStyle,
              textDecoration: 'none',
              display: 'inline-flex',
              alignItems: 'center',
            }}
          >
            Export
          </a>
          <button
            onClick={onSave}
            disabled={savingQuery || !canSave}
            style={{
              ...outlineButtonStyle,
              opacity: canSave ? 1 : 0.4,
              cursor: canSave ? 'pointer' : 'not-allowed',
            }}
          >
            {savingQuery ? 'Saving...' : 'Save Query'}
          </button>
        </>
      )}
    </div>
  )
}
