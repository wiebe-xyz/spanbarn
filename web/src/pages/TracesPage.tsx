import type { ReactElement } from 'react'
import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import type { SavedQuery } from '../api/types'
import { FilterBuilder } from '../components/filter/FilterBuilder'
import { andWith, fieldConditions, hasFilters, parseFilter } from '../filters/model'
import { ExclusionChips, SavedQueryChips } from './traces/Chips'
import { FilterActions } from './traces/FilterActions'
import { FilterFields } from './traces/FilterFields'
import { GroupsTable } from './traces/GroupsTable'
import { TraceList } from './traces/TraceList'
import { filtersFromParams, offsetFromParams, type Filters } from './traces/tracesFilters'
import { outlineButtonStyle } from './traces/tracesStyles'
import { useTracesData, type ViewMode } from './traces/useTracesData'

export function TracesPage(): ReactElement {
  const [searchParams] = useSearchParams()
  const [filters, setFilters] = useState<Filters>(() => filtersFromParams(searchParams))
  // 'grouped' = per-operation aggregate, 'detail' = individual traces for one operation
  const [viewMode, setViewMode] = useState<ViewMode>(() =>
    searchParams.get('operation') || searchParams.get('structure') || searchParams.get('filter') ? 'detail' : 'grouped',
  )
  const data = useTracesData(filters, viewMode, offsetFromParams(searchParams))

  const updateFilter = (key: keyof Filters, value: string | boolean) => {
    setFilters((prev) => ({ ...prev, [key]: value }))
  }

  const openOperationDetail = (operation: string, service: string) => {
    setFilters((prev) => ({ ...prev, operation, service }))
    setViewMode('detail')
  }

  const backToGroups = () => {
    setFilters((prev) => ({ ...prev, operation: '', structure: '' }))
    setViewMode('grouped')
  }

  const handleSearch = () => {
    // The grouped view aggregates root spans. Attribute filters apply to the trace list.
    if (viewMode === 'grouped' && hasFilters(filters.expr)) {
      setViewMode('detail')
    } else if (viewMode === 'grouped') {
      void data.searchGroups()
    } else {
      void data.searchTraces(0)
    }
  }

  const savedExpr = andWith(fieldConditions(filters), filters.expr)
  const canSave = savedExpr.filters.length > 0

  const applySavedQuery = (q: SavedQuery) => {
    // Saved queries hold one expression. The fixed fields move into it.
    setFilters((prev) => ({
      ...prev,
      service: '',
      operation: '',
      status: '',
      minDurationMs: '',
      expr: parseFilter(q.filters),
    }))
  }

  return (
    <div style={{ padding: 24 }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 12, marginBottom: 16 }}>
        {viewMode === 'detail' && (
          <button onClick={backToGroups} style={{ ...outlineButtonStyle, padding: '4px 12px' }}>
            ← Back
          </button>
        )}
        <h1 style={{ fontSize: 20, fontWeight: 600, margin: 0 }}>
          {viewMode === 'detail' ? `Traces — ${filters.operation || 'filtered'}` : 'Traces'}
        </h1>
      </div>

      <div style={{ marginBottom: 16 }}>
        <FilterFields filters={filters} viewMode={viewMode} services={data.services} onChange={updateFilter} />
        <FilterBuilder
          value={filters.expr}
          onChange={(expr) => setFilters((prev) => ({ ...prev, expr }))}
          projectId={data.projectId}
        />
        <FilterActions
          filters={filters}
          viewMode={viewMode}
          projectId={data.projectId}
          savedExpr={savedExpr}
          canSave={canSave}
          savingQuery={data.savingQuery}
          onSearch={handleSearch}
          onSave={() => { if (canSave) void data.saveQuery(savedExpr) }}
        />
      </div>

      {viewMode === 'detail' && data.savedQueries.length > 0 && (
        <SavedQueryChips queries={data.savedQueries} onApply={applySavedQuery} onDelete={(id) => void data.deleteSavedQuery(id)} />
      )}

      {data.error && (
        <div
          style={{
            padding: '8px 12px',
            background: 'rgba(239,68,68,0.1)',
            border: '1px solid #ef4444',
            borderRadius: 6,
            color: '#ef4444',
            marginBottom: 12,
            fontSize: 13,
          }}
        >
          {data.error}
        </div>
      )}

      {data.exclusions.length > 0 && (
        <ExclusionChips exclusions={data.exclusions} onRemove={(id) => void data.unexcludeOp(id)} />
      )}

      {viewMode === 'grouped' ? (
        <GroupsTable
          groups={data.groups}
          loading={data.loading}
          onOpen={openOperationDetail}
          onExclude={(op) => void data.excludeOp(op)}
        />
      ) : (
        <TraceList
          traces={data.traces}
          loading={data.loading}
          offset={data.offset}
          onPage={(offset) => void data.searchTraces(offset)}
          onExclude={(op) => void data.excludeOp(op)}
        />
      )}
    </div>
  )
}
