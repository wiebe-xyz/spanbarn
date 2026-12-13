import { useCallback, useEffect, useReducer, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import type { TraceGroupSummary, TraceSummary } from '../../api/types'
import { api } from '../../api/client'
import { filtersToParams, type Filters } from './tracesFilters'
import { groupsQuery, tracesQuery } from './tracesQuery'
import { useProjectScope, type Exclusion } from './useProjectScope'

export const PAGE_SIZE = 50

export type ViewMode = 'grouped' | 'detail'

type SearchState = {
  groups: TraceGroupSummary[]
  traces: TraceSummary[]
  loading: boolean
  error: string | null
  offset: number
}

type SearchAction =
  | { type: 'start' }
  | { type: 'groups'; groups: TraceGroupSummary[] }
  | { type: 'traces'; traces: TraceSummary[]; offset: number }
  | { type: 'failed'; message: string; clear: 'groups' | 'traces' }

const initialSearchState = (offset: number): SearchState => ({
  groups: [],
  traces: [],
  loading: true,
  error: null,
  offset,
})

// Only the newest search of each kind dispatches a result, so every result
// action also ends the loading state.
function searchReducer(state: SearchState, action: SearchAction): SearchState {
  switch (action.type) {
    case 'start':
      return { ...state, loading: true, error: null }
    case 'groups':
      return { ...state, groups: action.groups, loading: false }
    case 'traces':
      return { ...state, traces: action.traces, offset: action.offset, loading: false }
    case 'failed':
      return { ...state, [action.clear]: [], error: action.message, loading: false }
  }
}

/**
 * Everything the traces page fetches: the service list, the grouped table, the
 * trace list, and the project scope with its exclusions. It owns the stale
 * response guards, so only the newest search of each kind may write results.
 */
export function useTracesData(filters: Filters, viewMode: ViewMode, initialOffset: number) {
  const [, setSearchParams] = useSearchParams()
  const scope = useProjectScope(filters.project)
  const { exclusions, exclusionsReady } = scope

  const [state, dispatch] = useReducer(searchReducer, initialOffset, initialSearchState)
  const [services, setServices] = useState<string[]>([])

  const initialLoadDone = useRef(false)
  const exclusionsSearched = useRef<Exclusion[] | null>(null)
  const modeSearched = useRef<ViewMode>(viewMode)
  // A slow older response must not replace a newer one.
  const groupsSeq = useRef(0)
  const tracesSeq = useRef(0)

  useEffect(() => {
    api.getServices(new Date(filters.from).toISOString(), new Date(filters.to).toISOString(), false)
      .then((data) => {
        setServices((data ?? []).map((d) => d.service))
      })
      .catch(() => { /* ignore */ })
  }, [filters.from, filters.to])

  const searchGroups = useCallback(async () => {
    const seq = ++groupsSeq.current
    dispatch({ type: 'start' })
    try {
      const q = groupsQuery(filters, exclusions.map((e) => e.operation))
      const data = await api.getTraceGroups(q.from, q.to, q.service, q.status, q.minDurationUs, q.projectId, q.excludeOperations)
      if (seq !== groupsSeq.current) return
      dispatch({ type: 'groups', groups: data ?? [] })
      setSearchParams(filtersToParams(filters), { replace: true })
    } catch (err) {
      if (seq !== groupsSeq.current) return
      dispatch({ type: 'failed', message: err instanceof Error ? err.message : 'Search failed', clear: 'groups' })
    }
  }, [filters, exclusions, setSearchParams])

  const searchTraces = useCallback(
    async (newOffset: number = 0) => {
      const seq = ++tracesSeq.current
      dispatch({ type: 'start' })
      try {
        const data = await api.searchTraces(tracesQuery(filters, exclusions.map((e) => e.operation), PAGE_SIZE, newOffset))
        if (seq !== tracesSeq.current) return
        dispatch({ type: 'traces', traces: data, offset: newOffset })

        const urlParams = filtersToParams(filters)
        if (newOffset > 0) urlParams.set('offset', String(newOffset))
        setSearchParams(urlParams, { replace: true })
      } catch (err) {
        if (seq !== tracesSeq.current) return
        dispatch({ type: 'failed', message: err instanceof Error ? err.message : 'Search failed', clear: 'traces' })
      }
    },
    [filters, exclusions, setSearchParams],
  )

  // Initial load. Grouped mode fetches at once. Detail mode waits for the saved
  // exclusions, so one fetch carries both them and the offset from the URL.
  useEffect(() => {
    if (initialLoadDone.current || !exclusionsReady) return
    initialLoadDone.current = true
    modeSearched.current = viewMode
    exclusionsSearched.current = exclusions
    if (viewMode === 'grouped') void searchGroups()
    else void searchTraces(state.offset)
  }, [exclusionsReady, exclusions, viewMode, state.offset, searchGroups, searchTraces])

  // When the view switches to 'detail' (after clicking a group row), fetch traces.
  useEffect(() => {
    if (!initialLoadDone.current || modeSearched.current === viewMode) return
    modeSearched.current = viewMode
    if (viewMode !== 'detail') return
    exclusionsSearched.current = exclusions
    void searchTraces(0)
  }, [viewMode, exclusions, searchTraces])

  // Re-search when exclusions change: the grouped table or the trace list from page 1.
  useEffect(() => {
    if (!initialLoadDone.current || exclusionsSearched.current === exclusions) return
    exclusionsSearched.current = exclusions
    if (viewMode === 'grouped') void searchGroups()
    else void searchTraces(0)
  }, [exclusions, viewMode, searchGroups, searchTraces])

  return { ...scope, ...state, services, searchGroups, searchTraces }
}
