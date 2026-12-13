import { useCallback, useMemo, useState } from 'react'

// Missing values (null or undefined) sort last in both directions. Strings
// compare by locale, anything else as a number.
function compareValues(a: unknown, b: unknown, dir: 1 | -1): number {
  const aMissing = a === null || a === undefined
  const bMissing = b === null || b === undefined
  if (aMissing && bMissing) return 0
  if (aMissing) return 1
  if (bMissing) return -1
  if (typeof a === 'string' && typeof b === 'string') return a.localeCompare(b) * dir
  return ((a as number) - (b as number)) * dir
}

/**
 * Sort `rows` by one column and toggle it from the headers. Clicking the
 * active column flips the direction; clicking another column selects it,
 * ascending when it is in `ascendingFirst` and descending otherwise.
 */
export function useSortableRows<R, K extends keyof R & string>(
  rows: R[],
  defaultKey: K,
  defaultAscending: boolean,
  ascendingFirst: readonly K[],
): {
  sorted: R[]
  handleSort: (key: K) => void
  sortIcon: (key: K) => string
} {
  const [sortKey, setSortKey] = useState<K>(defaultKey)
  const [ascending, setAscending] = useState(defaultAscending)

  const handleSort = useCallback(
    (key: K) => {
      if (key === sortKey) {
        setAscending((a) => !a)
      } else {
        setSortKey(key)
        setAscending(ascendingFirst.includes(key))
      }
    },
    [sortKey, ascendingFirst],
  )

  const sorted = useMemo(() => {
    const dir = ascending ? 1 : -1
    return [...rows].sort((a, b) => compareValues(a[sortKey], b[sortKey], dir))
  }, [rows, sortKey, ascending])

  const sortIcon = useCallback(
    (key: K) => (key === sortKey ? (ascending ? ' ▲' : ' ▼') : ''),
    [sortKey, ascending],
  )

  return { sorted, handleSort, sortIcon }
}
