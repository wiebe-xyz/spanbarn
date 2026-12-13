import { useCallback, useEffect, useRef, useState } from 'react'

type Loaded<T> = { data: T | null; key: string | null }

/**
 * Fetch a page's data whenever `key` changes. The key names every input of the
 * fetch (range, service, filters), so the fetcher can read them from its own
 * closure. `loading` is true while the loaded key differs from the current
 * one, so a page shows its skeleton after a parameter change and keeps the old
 * rows during an auto refresh. A rejected fetch keeps the rows on screen
 * (the API client reports the failure) and ends loading. A counter drops the
 * response of a superseded request.
 *
 * `refresh` re-runs the fetch for the current key without touching `loading`;
 * its identity is stable, so an interval driving it is not reset by a render.
 */
export function useRangeQuery<T>(key: string, fetcher: () => Promise<T>): {
  data: T | null
  loading: boolean
  refresh: () => void
} {
  const [state, setState] = useState<Loaded<T>>({ data: null, key: null })
  const [tick, setTick] = useState(0)
  const idRef = useRef(0)
  const fetcherRef = useRef(fetcher)
  useEffect(() => {
    fetcherRef.current = fetcher
  })

  useEffect(() => {
    const id = ++idRef.current
    fetcherRef
      .current()
      .then((data) => {
        if (id === idRef.current) setState({ data, key })
      })
      .catch(() => {
        if (id === idRef.current) setState((s) => ({ ...s, key }))
      })
  }, [key, tick])

  const refresh = useCallback(() => setTick((t) => t + 1), [])
  return { data: state.data, loading: state.key !== key, refresh }
}
