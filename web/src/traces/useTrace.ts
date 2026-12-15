import { useEffect, useState } from 'react'
import type { TraceDetail } from '../api/types'

export interface TraceState {
  trace: TraceDetail | null
  loading: boolean
  error: string | null
}

// useTrace loads one trace by id. It starts in the loading state and stays
// there when no id is given, as the page did before the split.
export function useTrace(traceId: string | undefined): TraceState {
  const [trace, setTrace] = useState<TraceDetail | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!traceId) return
    fetch(`/api/v1/traces/${traceId}`)
      .then((r) => {
        if (!r.ok) throw new Error(`HTTP ${r.status}`)
        return r.json()
      })
      .then((data: TraceDetail) => {
        setTrace(data)
        setError(null)
      })
      .catch((err) => {
        setError(err instanceof Error ? err.message : 'Failed to load trace')
      })
      .finally(() => {
        setLoading(false)
      })
  }, [traceId])

  return { trace, loading, error }
}
