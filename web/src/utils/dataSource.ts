import type { DataSource } from '../api/dashboardTypes'

/** What a table's rows were counted from: one store, or several. */
export type RowsSource = DataSource | 'mixed'

/**
 * The store a list of rows was counted from, read from every row. Rows that
 * carry no source are skipped. An empty list, or one where no row names a
 * source, has none to report; rows that name different stores are 'mixed'.
 */
export function sourceOf(rows: readonly { source?: DataSource }[]): RowsSource | undefined {
  let found: DataSource | undefined
  for (const row of rows) {
    if (!row.source) continue
    if (found && row.source !== found) return 'mixed'
    found = row.source
  }
  return found
}
