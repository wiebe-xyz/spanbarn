import { useCallback, useEffect, useState } from 'react'
import type { SavedQuery } from '../../api/types'
import { api } from '../../api/client'
import { describeFilter, type FilterExpr } from '../../filters/model'

export type Exclusion = { id: number; operation: string }

/**
 * The project the traces page is scoped to, plus what belongs to it: the saved
 * queries and the operation exclusions. They load once the project is known.
 * Without a project the page loads with none of them.
 */
export function useProjectScope(filtersProject: string) {
  const [projectId, setProjectId] = useState(0)
  const [savedQueries, setSavedQueries] = useState<SavedQuery[]>([])
  const [savingQuery, setSavingQuery] = useState(false)
  const [exclusions, setExclusions] = useState<Exclusion[]>([])
  // The first detail fetch waits for the saved exclusions so it carries them
  // and the offset from the URL; a later change re-searches from page 1.
  const [exclusionsReady, setExclusionsReady] = useState(false)

  const loadExclusions = useCallback(async (forProject: number) => {
    try {
      const data = await api.listTraceExclusions(forProject)
      setExclusions(data ?? [])
    } catch { /* ignore */ } finally {
      setExclusionsReady(true)
    }
  }, [])

  useEffect(() => {
    api.listProjects().then((p) => {
      const id = Number(filtersProject) || (p?.[0]?.id ?? 0)
      setProjectId(id)
      if (id <= 0) {
        setExclusionsReady(true)
        return
      }
      api.getSavedQueries(id).then(setSavedQueries).catch(() => {})
      void loadExclusions(id)
    }).catch(() => setExclusionsReady(true))
  }, [loadExclusions, filtersProject])

  const excludeOp = async (op: string) => {
    if (exclusions.some((e) => e.operation === op)) return
    try {
      const { id } = await api.createTraceExclusion(op, projectId)
      setExclusions((prev) => [...prev, { id, operation: op }])
    } catch { /* ignore */ }
  }

  const unexcludeOp = async (id: number) => {
    try {
      await api.deleteTraceExclusion(id)
      setExclusions((prev) => prev.filter((e) => e.id !== id))
    } catch { /* ignore */ }
  }

  const saveQuery = async (expr: FilterExpr) => {
    const name = describeFilter(expr).slice(0, 80) || 'Unnamed query'
    setSavingQuery(true)
    try {
      await api.createSavedQuery({ projectId, name, filters: expr })
      const updated = await api.getSavedQueries(projectId)
      setSavedQueries(updated)
    } catch {
      // ignore
    } finally {
      setSavingQuery(false)
    }
  }

  const deleteSavedQuery = async (id: number) => {
    try {
      await api.deleteSavedQuery(id)
      setSavedQueries((prev) => prev.filter((q) => q.id !== id))
    } catch { /* ignore */ }
  }

  return {
    projectId,
    savedQueries,
    savingQuery,
    exclusions,
    exclusionsReady,
    excludeOp,
    unexcludeOp,
    saveQuery,
    deleteSavedQuery,
  }
}
