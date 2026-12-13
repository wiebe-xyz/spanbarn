import { describe, it, expect } from 'vitest'
import { renderHook, act } from '@testing-library/react'
import { useSortableRows } from './useSortableRows'

type Row = { name: string; count: number; score: number | null }
const rows: Row[] = [
  { name: 'b', count: 2, score: null },
  { name: 'a', count: 3, score: 5 },
  { name: 'c', count: 1, score: 9 },
]
const ASC_FIRST: (keyof Row)[] = ['name']

describe('useSortableRows', () => {
  it('starts on the default column and direction', () => {
    const { result } = renderHook(() => useSortableRows(rows, 'count', false, ASC_FIRST))
    expect(result.current.sorted.map((r) => r.name)).toEqual(['a', 'b', 'c'])
    expect(result.current.sortIcon('count')).toBe(' ▼')
    expect(result.current.sortIcon('name')).toBe('')
  })

  it('flips the active column and starts a new one in its natural direction', () => {
    const { result } = renderHook(() => useSortableRows(rows, 'count', false, ASC_FIRST))
    act(() => result.current.handleSort('count'))
    expect(result.current.sorted.map((r) => r.count)).toEqual([1, 2, 3])
    expect(result.current.sortIcon('count')).toBe(' ▲')

    act(() => result.current.handleSort('name'))
    expect(result.current.sorted.map((r) => r.name)).toEqual(['a', 'b', 'c'])
    expect(result.current.sortIcon('name')).toBe(' ▲')

    act(() => result.current.handleSort('score'))
    expect(result.current.sortIcon('score')).toBe(' ▼')
  })

  it('puts missing values last in both directions', () => {
    const { result } = renderHook(() => useSortableRows(rows, 'score', false, ASC_FIRST))
    expect(result.current.sorted.map((r) => r.score)).toEqual([9, 5, null])
    act(() => result.current.handleSort('score'))
    expect(result.current.sorted.map((r) => r.score)).toEqual([5, 9, null])
  })

  it('does not change the rows it is given', () => {
    const input = [...rows]
    renderHook(() => useSortableRows(input, 'name', true, ASC_FIRST))
    expect(input).toEqual(rows)
  })
})
