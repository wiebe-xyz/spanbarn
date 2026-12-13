/** A saved trace query. */
export type SavedQuery = {
  id: number
  projectId: number
  name: string
  service: string
  operation: string
  status: string
  minDurationUs: number
  /** The shared filter model (see filters/model.ts). Null when the query has none. */
  filters: unknown
  /** The rest of a board query. Absent on a plain trace filter. */
  definition?: QueryDefinition
  createdAt: string
}

/** What a board stores of a query besides its filter. It mirrors the group-by endpoint parameters. */
export type QueryDefinition = {
  groupBy: string[]
  calcs: string[]
  orderBy?: string
  asc?: boolean
  limit?: number
  sample?: number
  /** The calculation a chart panel draws. Defaults to the first. */
  chartCalc?: string
  /** The query of a metric panel, which has no span calculations. */
  metric?: MetricPanelQuery
}

/** One OTLP metric, optionally one line per value of the group-by attributes. */
export type MetricPanelQuery = {
  name: string
  groupBy?: string[]
}

/** How a panel draws: a span query as a table or chart, or a metric series. */
export type PanelView = 'table' | 'chart' | 'metric'

export type BoardPanel = {
  id: number
  boardId: number
  savedQueryId: number
  title: string
  view: PanelView
  position: number
  query: SavedQuery
}

/** An ordered grid of query panels sharing one time range. */
export type Board = {
  id: number
  projectId: number
  name: string
  /** One of the group-by ranges: 1h, 24h, 7d or 30d. */
  timeRange: string
  /** 0 is off. */
  refreshSeconds: number
  panels: BoardPanel[]
  createdAt: string
  updatedAt: string
}

export type BoardSettings = { name: string; timeRange: string; refreshSeconds: number }

export type NewPanel = {
  title: string
  view: PanelView
  filters?: unknown
  definition: QueryDefinition
}
