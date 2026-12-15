import type { CSSProperties, ReactElement, ReactNode } from 'react'

export interface Column<R, K extends string> {
  /** Stable key of the column; also the React key of its header. */
  id: string
  header: ReactNode
  /** The sort key this header toggles. A column without one is not sortable. */
  sortKey?: K
  align?: 'left' | 'right' | 'center'
  /** Width in px of the grey bar shown in this column while loading. */
  skeletonWidth: number
  className?: string
  cellStyle?: (row: R) => CSSProperties
  cellTitle?: (row: R) => string
  render: (row: R) => ReactNode
}

export interface SortControls<K extends string> {
  handleSort: (key: K) => void
  sortIcon: (key: K) => string
}

const SKELETON_ROWS = 5

/**
 * The card, scroll wrapper and table of the list pages: clickable sortable
 * headers, skeleton rows while loading, one message row when empty, and one
 * row per item. `rows` arrive sorted; `sort` carries the header toggles.
 */
export function SortableTable<R, K extends string>({
  columns, rows, loading, sort, emptyMessage, rowKey, onRowClick, minWidth,
}: {
  columns: Column<R, K>[]
  rows: R[]
  loading: boolean
  sort: SortControls<K>
  emptyMessage: string
  rowKey: (row: R) => string
  onRowClick: (row: R) => void
  minWidth?: number
}): ReactElement {
  return (
    <div className="card" style={{ padding: 0, overflow: 'hidden' }}>
      <div style={{ overflowX: 'auto' }}>
        <table style={minWidth ? { minWidth } : undefined}>
          <thead>
            <tr>
              {columns.map((col) => {
                const sortKey = col.sortKey
                return (
                  <th
                    key={col.id}
                    style={{
                      textAlign: col.align,
                      cursor: sortKey ? 'pointer' : undefined,
                      userSelect: sortKey ? 'none' : undefined,
                    }}
                    onClick={sortKey ? () => sort.handleSort(sortKey) : undefined}
                  >
                    {col.header}{sortKey ? sort.sortIcon(sortKey) : null}
                  </th>
                )
              })}
            </tr>
          </thead>
          <tbody>
            {loading
              ? Array.from({ length: SKELETON_ROWS }).map((_, i) => (
                  <tr key={i}>
                    {columns.map((col) => (
                      <td key={col.id}>
                        <div className="skeleton" style={{ height: 18, width: col.skeletonWidth }} />
                      </td>
                    ))}
                  </tr>
                ))
              : rows.length === 0
                ? (
                    <tr>
                      <td colSpan={columns.length} style={{ textAlign: 'center', color: 'var(--text-muted)', padding: '2rem' }}>
                        {emptyMessage}
                      </td>
                    </tr>
                  )
                : rows.map((row) => (
                    <tr key={rowKey(row)} style={{ cursor: 'pointer' }} onClick={() => onRowClick(row)}>
                      {columns.map((col) => (
                        <td
                          key={col.id}
                          className={col.className}
                          style={{ textAlign: col.align, ...col.cellStyle?.(row) }}
                          title={col.cellTitle?.(row)}
                        >
                          {col.render(row)}
                        </td>
                      ))}
                    </tr>
                  ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
