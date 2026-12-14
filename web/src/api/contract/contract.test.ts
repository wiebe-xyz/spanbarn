import { describe, expect, it } from 'vitest'
import type { DashboardCounts, DashboardHeatmap, DashboardHeatmapCell, DashboardPercentiles } from '../dashboardTypes'
import type {
  Alert,
  AnalyzeResponse,
  AnalyzeRow,
  AnalyzeSeriesResponse,
  AttributeComparison,
  AttributeDifference,
  AttributeDiscovery,
  AttributeKey,
  AttributeValue,
  AttributeValueShare,
  Board,
  BoardPanel,
  DatabaseQuerySpan,
  DatabaseQuerySummary,
  DependencySummary,
  HealthResponse,
  HeatmapResult,
  LogHistogramBucket,
  OperationSummary,
  OrphanSpanGroup,
  PromptRecord,
  PromptSummary,
  QueryDefinition,
  Release,
  RootlessTraces,
  SavedQuery,
  ServiceMap,
  ServiceMapEdge,
  ServiceMapNode,
  ServiceSummary,
  SingleSpanTraceGroup,
  Span,
  SpanNameSummary,
  TimeseriesBucket,
  TraceDetail,
  TraceGroupSummary,
  TraceSummary,
  VersionSummary,
  WebVitalSummary,
  WebVitalTimeseriesBucket,
} from '../types'
import { apiTypeFields } from './apiTypeFields'

// The TypeScript type of each name below is held to the JSON field names the Go
// struct of the same name sends (apiTypeFields.ts, generated and checked by
// internal/api/contract_test.go). A field renamed, added or dropped on one side
// only breaks `tsc -b` here, with the type and the field named in the error.
interface Registry {
  Alert: Alert
  AnalyzeResponse: AnalyzeResponse
  AnalyzeRow: AnalyzeRow
  AnalyzeSeriesResponse: AnalyzeSeriesResponse
  AttributeComparison: AttributeComparison
  AttributeDifference: AttributeDifference
  AttributeDiscovery: AttributeDiscovery
  AttributeKey: AttributeKey
  AttributeValue: AttributeValue
  AttributeValueShare: AttributeValueShare
  Board: Board
  BoardPanel: BoardPanel
  DashboardCounts: DashboardCounts
  DashboardHeatmap: DashboardHeatmap
  DashboardHeatmapCell: DashboardHeatmapCell
  DashboardPercentiles: DashboardPercentiles
  DatabaseQuerySpan: DatabaseQuerySpan
  DatabaseQuerySummary: DatabaseQuerySummary
  DependencySummary: DependencySummary
  HealthResponse: HealthResponse
  HeatmapResult: HeatmapResult
  LogHistogramBucket: LogHistogramBucket
  OperationSummary: OperationSummary
  OrphanSpanGroup: OrphanSpanGroup
  PromptRecord: PromptRecord
  PromptSummary: PromptSummary
  QueryDefinition: QueryDefinition
  Release: Release
  RootlessTraces: RootlessTraces
  SavedQuery: SavedQuery
  ServiceMap: ServiceMap
  ServiceMapEdge: ServiceMapEdge
  ServiceMapNode: ServiceMapNode
  ServiceSummary: ServiceSummary
  SingleSpanTraceGroup: SingleSpanTraceGroup
  Span: Span
  SpanNameSummary: SpanNameSummary
  TimeseriesBucket: TimeseriesBucket
  TraceDetail: TraceDetail
  TraceGroupSummary: TraceGroupSummary
  TraceSummary: TraceSummary
  VersionSummary: VersionSummary
  WebVitalSummary: WebVitalSummary
  WebVitalTimeseriesBucket: WebVitalTimeseriesBucket
}

type Fields = typeof apiTypeFields
type Sent<K extends keyof Fields> = Fields[K][number]
type Declared<K extends keyof Fields> = K extends keyof Registry ? keyof Registry[K] : never

// Each drifted field becomes one string literal, so the compiler error reads as
// the sentence naming it.
type Drift = {
  [K in keyof Fields]:
    | `${K}: Go sends '${Exclude<Sent<K>, Declared<K>> & string}', the TypeScript type has no such field`
    | `${K}: the TypeScript type declares '${Exclude<Declared<K>, Sent<K>> & string}', Go does not send it`
}[keyof Fields]

type Unpaired = Exclude<keyof Fields, keyof Registry> | Exclude<keyof Registry, keyof Fields>

const noDrift: [Drift] extends [never] ? true : { [M in Drift]: never } = true
const everyTypePaired: [Unpaired] extends [never] ? true : { [K in Unpaired]: never } = true

describe('API type contract', () => {
  it('declares every field the Go structs send and no other', () => {
    expect(noDrift).toBe(true)
  })

  it('pairs every generated entry with a registered type', () => {
    expect(everyTypePaired).toBe(true)
    expect(Object.keys(apiTypeFields)).toHaveLength(44)
  })
})
